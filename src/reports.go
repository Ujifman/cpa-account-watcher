package main

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"
)

const reportSettingsRoute = managementBase + "/reports/settings"
const reportSendRoute = managementBase + "/reports/send"

type reportSender interface {
	sendReport(context.Context, scheduledRecipient, []reportPage) error
}

type scheduledReports struct {
	mu        sync.Mutex
	path      string
	cfg       reportSettings
	scheduler *reportScheduler
	batches   *reportBatches
	sender    reportSender
	stopped   bool
}

func newScheduledReports(ctx context.Context, path string, source telemetry, destination reportSender) *scheduledReports {
	cfg, err := loadReportSettings(path)
	if err != nil {
		log.Print("account-watcher: настройки сводок не прочитаны, сводки выключены")
		cfg = reportSettings{}
	}
	batches := &reportBatches{ctx: ctx, source: source}
	scheduler := newReportScheduler(ctx, func(ctx context.Context, r scheduledRecipient, slot time.Time) {
		logReportSlot(r, slot, "started")
		snapshot, ok := batches.read(ctx, slot)
		if !ok {
			logReportSlot(r, slot, "canceled")
			return
		}
		if err := deliverReport(ctx, destination, r, snapshot); err != nil {
			logReportSlot(r, slot, "failed")
			return
		}
		logReportSlot(r, slot, "sent")
	})
	scheduler.replace(cfg)
	return &scheduledReports{path: path, cfg: cfg, scheduler: scheduler, batches: batches, sender: destination}
}

func deliverReport(ctx context.Context, destination reportSender, r scheduledRecipient, snapshot reportSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	zone, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return err
	}
	pages, err := renderReport(ctx, snapshot, zone)
	if err != nil {
		if ctx.Err() == nil {
			log.Print("account-watcher: не удалось сформировать сводку")
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err = destination.sendReport(sendCtx, r, pages)
	if err != nil {
		log.Printf("account-watcher: %s: %v", r.Type, err)
	}
	return err
}

func (r *scheduledReports) sendNow(req managementRequest) managementResponse {
	if req.Method != "POST" {
		return apiError(405, "method not allowed")
	}
	var input struct {
		RecipientID string `json:"recipientId"`
	}
	if decodeJSON(req.Body, &input) != nil || input.RecipientID == "" {
		return apiError(400, "Укажите идентификатор сохранённого чата.")
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return apiError(503, "Account Watcher reports are stopping")
	}
	index := slices.IndexFunc(r.cfg.Recipients, func(chat scheduledRecipient) bool { return chat.ID == input.RecipientID })
	if index < 0 {
		r.mu.Unlock()
		return apiError(404, "Чат не найден. Обновите список сводок.")
	}
	chat := r.cfg.Recipients[index]
	if chat.Disabled {
		r.mu.Unlock()
		return apiError(409, "Чат выключен. Включите его и сохраните настройки.")
	}
	r.scheduler.mu.Lock()
	ctx, ok := r.scheduler.beginLocked(chat, true)
	r.scheduler.mu.Unlock()
	r.mu.Unlock()
	if !ok {
		return apiError(409, "Сводка для этого чата уже отправляется.")
	}
	defer r.scheduler.finish(chat.ID)
	// Ручной снимок не заменяет общие данные получателей одного планового запуска.
	snapshot := collectReport(ctx, r.batches.source)
	if err := deliverReport(ctx, r.sender, chat, snapshot); err != nil {
		if ctx.Err() != nil {
			return apiError(409, "Отправка прервана. Проверьте чат.")
		}
		return apiError(502, "Не удалось подтвердить отправку всей сводки. Проверьте чат перед повтором.")
	}
	return apiJSON(200, map[string]bool{"sent": true, "accountsFailed": snapshot.AccountsFailed})
}

func (r *scheduledReports) manage(req managementRequest) managementResponse {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return apiError(503, "Account Watcher reports are stopping")
	}
	switch req.Method {
	case "GET":
		return apiJSON(200, r.cfg.public(time.Now()))
	case "PUT":
		var input reportSettings
		if err := decodeJSON(req.Body, &input); err != nil {
			return apiError(400, err.Error())
		}
		if input.Recipients == nil {
			return apiError(400, "recipients must be an array")
		}
		next, err := input.prepare(r.cfg, time.Now())
		if err != nil {
			return apiError(400, err.Error())
		}
		if err := saveReportSettings(r.path, next); err != nil {
			if errors.Is(err, errSettingsTooLarge) {
				return apiError(400, err.Error())
			}
			return apiError(500, "cannot save Account Watcher reports")
		}
		r.cfg = next
		r.scheduler.replace(next)
		return apiJSON(200, next.public(time.Now()))
	default:
		return apiError(405, "method not allowed")
	}
}

func (r *scheduledReports) stop() {
	r.mu.Lock()
	r.stopped = true
	r.mu.Unlock()
	r.scheduler.stop()
	r.batches.wg.Wait()
}

// Readers due in the same slot share collection, but deliver independently.
type reportBatches struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	ctx    context.Context
	source telemetry
	latest *reportBatch
}

type reportBatch struct {
	slot     time.Time
	done     chan struct{}
	cancel   context.CancelFunc
	readers  int
	snapshot reportSnapshot
}

func (b *reportBatches) read(ctx context.Context, slot time.Time) (reportSnapshot, bool) {
	b.mu.Lock()
	batch := b.latest
	if batch == nil || !batch.slot.Equal(slot) {
		readCtx, cancel := context.WithCancel(b.ctx)
		batch = &reportBatch{slot: slot, done: make(chan struct{}), cancel: cancel}
		b.latest = batch
		b.wg.Go(func() {
			batch.snapshot = collectReport(readCtx, b.source)
			close(batch.done)
			cancel()
		})
	}
	batch.readers++
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		batch.readers--
		if batch.readers == 0 {
			select {
			case <-batch.done:
			default:
				batch.cancel()
				if b.latest == batch {
					b.latest = nil
				}
			}
		}
	}()
	select {
	case <-ctx.Done():
		return reportSnapshot{}, false
	case <-batch.done:
		return batch.snapshot, true
	}
}
