package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

var reportCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func parseReportSchedule(r scheduledRecipient) (*cron.SpecSchedule, error) {
	expr := strings.TrimSpace(r.Cron)
	if len(strings.Fields(expr)) != 5 || strings.HasPrefix(expr, "@") || strings.Contains(expr, "=") {
		return nil, fmt.Errorf("%w: cron должен содержать пять полей без секунд и TZ", errReportValidation)
	}
	parsed, err := reportCronParser.Parse(expr)
	if err != nil {
		return nil, fmt.Errorf("%w: неверное выражение cron", errReportValidation)
	}
	zone := r.Timezone
	if zone == "" {
		zone = "UTC"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return nil, fmt.Errorf("%w: timezone должен быть часовым поясом IANA", errReportValidation)
	}
	schedule := parsed.(*cron.SpecSchedule)
	schedule.Location = loc
	return schedule, nil
}

type reportScheduleEntry struct {
	recipient scheduledRecipient
	schedule  *cron.SpecSchedule
	next      time.Time
}

type reportRun struct {
	recipient scheduledRecipient
	manual    bool
	cancel    context.CancelFunc
}

type reportScheduler struct {
	ctx    context.Context
	cancel context.CancelFunc
	now    func() time.Time
	run    func(context.Context, scheduledRecipient, time.Time)
	wake   chan struct{}
	wg     sync.WaitGroup

	mu      sync.Mutex
	entries map[string]*reportScheduleEntry
	active  map[string]reportRun
}

func newReportScheduler(parent context.Context, run func(ctx context.Context, r scheduledRecipient, slot time.Time)) *reportScheduler {
	s := newReportSchedulerWithClock(parent, run, time.Now)
	s.wg.Add(1)
	go s.loop()
	return s
}

func newReportSchedulerWithClock(parent context.Context, run func(context.Context, scheduledRecipient, time.Time), now func() time.Time) *reportScheduler {
	ctx, cancel := context.WithCancel(parent)
	return &reportScheduler{
		ctx: ctx, cancel: cancel, run: run, now: now,
		wake: make(chan struct{}, 1), active: make(map[string]reportRun),
	}
}

// replace принимает настройки после успешного prepare и сохранения.
func (s *reportScheduler) replace(cfg reportSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	entries := make(map[string]*reportScheduleEntry)
	if cfg.Enabled {
		now := s.now()
		for _, r := range cfg.Recipients {
			if r.Disabled {
				continue
			}
			if old := s.entries[r.ID]; old != nil && old.recipient == r {
				entries[r.ID] = old
				continue
			}
			if schedule, err := parseReportSchedule(r); err == nil {
				entries[r.ID] = &reportScheduleEntry{r, schedule, schedule.Next(now.In(schedule.Location))}
			}
		}
	}
	for id, job := range s.active {
		// Ручной запуск зависит от настроек чата, но не от общего выключателя расписания.
		if job.manual {
			if !slices.Contains(cfg.Recipients, job.recipient) {
				job.cancel()
			}
		} else if entries[id] != s.entries[id] {
			job.cancel()
		}
	}
	s.entries = entries
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *reportScheduler) stop() {
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *reportScheduler) loop() {
	defer s.wg.Done()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
		}
		timer.Stop()
		if delay := s.step(); delay > 0 {
			timer.Reset(delay)
		}
	}
}

func (s *reportScheduler) step() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return 0
	}

	now := s.now()
	var delay time.Duration
	for _, entry := range s.entries {
		slot := entry.next
		if slot.IsZero() {
			continue
		}
		if !slot.After(now) {
			entry.next = entry.schedule.Next(now.In(entry.schedule.Location))
			// Опоздание в пределах минуты допустимо, более старый слот пропускается.
			if now.Sub(slot) < time.Minute {
				if ctx, ok := s.beginLocked(entry.recipient, false); ok {
					go s.execute(ctx, entry.recipient, slot)
				}
			}
		}
		if !entry.next.IsZero() {
			wait := min(entry.next.Sub(now), time.Minute)
			if delay == 0 || wait < delay {
				delay = wait
			}
		}
	}
	return delay
}

func (s *reportScheduler) beginLocked(r scheduledRecipient, manual bool) (context.Context, bool) {
	if _, busy := s.active[r.ID]; busy || s.ctx.Err() != nil {
		return nil, false
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.active[r.ID] = reportRun{recipient: r, manual: manual, cancel: cancel}
	s.wg.Add(1)
	return ctx, true
}

func (s *reportScheduler) finish(id string) {
	s.mu.Lock()
	// Отмена не освобождает ID, пока работа действительно не завершится.
	s.active[id].cancel()
	delete(s.active, id)
	s.mu.Unlock()
	s.wg.Done()
}

func (s *reportScheduler) execute(ctx context.Context, r scheduledRecipient, slot time.Time) {
	defer s.finish(r.ID)
	if elapsed := s.now().Sub(slot); elapsed >= 0 && elapsed < time.Minute && ctx.Err() == nil {
		s.run(ctx, r, slot)
	}
}
