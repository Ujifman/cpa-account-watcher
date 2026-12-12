package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type telemetry interface {
	accounts(context.Context) ([]observedAccount, error)
	quotas(context.Context, observedAccount) ([]observedQuota, error)
}

type sender interface {
	send(context.Context, webhook, alert) error
	test(context.Context, webhook, []string) (string, string)
}

type recipient struct {
	config webhook
	queue  chan alert
	cancel context.CancelFunc
}

type watcher struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	reports                *scheduledReports
	cpa                    telemetry
	delivery               sender
	path                   string
	saveMu                 sync.Mutex
	mu                     sync.Mutex
	cfg                    settings
	stopped                bool
	targets                map[string]*recipient
	errors, pauses, quotas *rules
	accounts               []observedAccount
	failures               chan observedFailure
	unmapped               []observedFailure
	dropped                atomic.Uint64
}

func newWatcher(path string, cpa telemetry, delivery sender) (*watcher, error) {
	cfg, err := loadSettings(path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &watcher{ctx: ctx, cancel: cancel, cpa: cpa, delivery: delivery, path: path, cfg: cfg,
		errors: newRules(), pauses: newRules(), quotas: newRules(), targets: map[string]*recipient{},
		failures: make(chan observedFailure, 1024)}
	w.setTargets(cfg.Webhooks)
	return w, nil
}

func (w *watcher) start() {
	w.wg.Add(3)
	go w.runFailures()
	go w.runPoll(15*time.Second, w.pollAccounts)
	go w.runPoll(time.Minute, w.pollQuotas)
}

func (w *watcher) stop() {
	w.saveMu.Lock()
	w.mu.Lock()
	w.stopped = true
	w.cancel()
	w.mu.Unlock()
	w.saveMu.Unlock()
	if w.reports != nil {
		w.reports.stop()
	}
	w.wg.Wait()
}

func (w *watcher) runPoll(interval time.Duration, poll func()) {
	defer w.wg.Done()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-timer.C:
			poll()
			timer.Reset(interval)
		}
	}
}

func (w *watcher) runFailures() {
	defer w.wg.Done()
	for {
		select {
		case <-w.ctx.Done():
			return
		case event := <-w.failures:
			w.observeFailure(event)
		}
	}
}

func (w *watcher) addFailure(event observedFailure) {
	select {
	case <-w.ctx.Done():
	case w.failures <- event:
	default:
		w.dropped.Add(1)
	}
}

func (w *watcher) setTargets(config []webhook) {
	next := make(map[string]*recipient, len(config))
	for _, c := range config {
		if old := w.targets[c.ID]; old != nil &&
			old.config.Type == c.Type &&
			old.config.URL == c.URL && old.config.ChatID == c.ChatID && old.config.BotToken == c.BotToken &&
			maps.Equal(old.config.Headers, c.Headers) {
			next[c.ID] = old
			continue
		}
		ctx, cancel := context.WithCancel(w.ctx)
		r := &recipient{config: c, queue: make(chan alert, 128), cancel: cancel}
		next[c.ID] = r
		w.wg.Add(1)
		go w.runRecipient(ctx, r)
	}
	for id, old := range w.targets {
		if next[id] != old {
			old.cancel()
		}
	}
	w.targets = next
}

func (w *watcher) runRecipient(ctx context.Context, r *recipient) {
	defer w.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-r.queue:
			if ctx.Err() != nil {
				return
			}
			if err := w.delivery.send(ctx, r.config, event); err != nil && ctx.Err() == nil {
				log.Print("account-watcher: доставка на один из настроенных вебхуков не удалась")
			}
		}
	}
}

// emit is called with w.mu held and never waits on the network.
func (w *watcher) emit(event alert) {
	if w.stopped {
		return
	}
	for _, r := range w.targets {
		select {
		case r.queue <- event:
		default:
			w.dropped.Add(1)
		}
	}
}

func (w *watcher) replace(input settings) (publicSettings, int, error) {
	w.saveMu.Lock()
	defer w.saveMu.Unlock()
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return publicSettings{}, 503, fmt.Errorf("Account Watcher is stopping")
	}
	previous := w.cfg
	w.mu.Unlock()
	next, err := input.prepare(previous)
	if err != nil {
		return publicSettings{}, 400, err
	}
	if err = saveSettings(w.path, next); err != nil {
		if errors.Is(err, errSettingsTooLarge) {
			return publicSettings{}, 400, err
		}
		return publicSettings{}, 500, fmt.Errorf("cannot save Account Watcher settings")
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if previous.ErrorThreshold != next.ErrorThreshold || previous.ErrorWindowSeconds != next.ErrorWindowSeconds {
		w.errors = newRules()
		w.unmapped = nil
	}
	if !slices.Equal(previous.QuotaRemainingThresholds, next.QuotaRemainingThresholds) {
		w.quotas = newRules()
	}
	w.cfg = next
	w.setTargets(next.Webhooks)
	return next.public(), 200, nil
}

func accountKey(a observedAccount) string {
	if a.ID != "" {
		return "id:" + a.ID
	}
	if a.Index != "" {
		return "index:" + a.Index
	}
	return ""
}

func (w *watcher) observeFailure(f observedFailure) {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.observeFailureLocked(now, f) || !f.At.After(now.Add(-w.cfg.window())) {
		return
	}
	if len(w.unmapped) == cap(w.failures) {
		w.dropped.Add(1)
		return
	}
	w.unmapped = append(w.unmapped, f)
}

// Failures with only an index wait for the account snapshot so the same
// account cannot accumulate separate counters before and after discovery.
func (w *watcher) observeFailureLocked(now time.Time, f observedFailure) bool {
	var key string
	name := "Аккаунт с неизвестным именем"
	if f.AccountIndex != "" {
		name = "Аккаунт " + f.AccountIndex
	}
	if f.AccountID != "" {
		key = "id:" + f.AccountID
	}
	for _, a := range w.accounts {
		switch {
		case f.AccountID != "" && a.ID != "":
			if f.AccountID != a.ID {
				continue
			}
		default:
			if f.AccountIndex == "" || f.AccountIndex != a.Index {
				continue
			}
		}
		name = a.Name
		if f.AccountID == "" {
			key = accountKey(a)
		}
		if a.ID != "" || f.AccountID == "" {
			break
		}
	}
	if key == "" {
		return false
	}
	if count, send := w.errors.failure(now, key, f.RequestID, f.At, w.cfg.ErrorThreshold, w.cfg.window()); send {
		w.emit(alert{Type: "account_errors", Account: name, ObservedAt: now,
			Text:    fmt.Sprintf("%s: %d ошибок за %s (порог %d).", name, count, w.cfg.window(), w.cfg.ErrorThreshold),
			Details: map[string]any{"count": count, "threshold": w.cfg.ErrorThreshold, "windowSeconds": w.cfg.ErrorWindowSeconds}})
	}
	return true
}

func (w *watcher) pollAccounts() {
	if dropped := w.dropped.Swap(0); dropped > 0 {
		log.Printf("account-watcher: пропущено записей при переполнении очереди: %d", dropped)
	}
	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	defer cancel()
	accounts, err := w.cpa.accounts(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.accounts = accounts
	pending := w.unmapped[:0]
	for _, event := range w.unmapped {
		if event.At.After(now.Add(-w.cfg.window())) && !w.observeFailureLocked(now, event) {
			pending = append(pending, event)
		}
	}
	clear(w.unmapped[len(pending):])
	w.unmapped = pending
	for _, a := range accounts {
		if key := accountKey(a); key != "" && w.pauses.pause(key, a.Paused) {
			w.emit(alert{Type: "models_paused", Account: a.Name, ObservedAt: now,
				Text: fmt.Sprintf("%s: хотя бы одна модель временно недоступна.", a.Name)})
		}
	}
}

func (w *watcher) pollQuotas() {
	w.mu.Lock()
	accounts, thresholds, state := w.accounts, w.cfg.QuotaRemainingThresholds, w.quotas
	w.mu.Unlock()
	if len(thresholds) == 0 {
		return
	}
	for _, a := range accounts {
		if w.ctx.Err() != nil {
			return
		}
		if a.QuotaPlugin == "" || accountKey(a) == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(w.ctx, 5*time.Second)
		windows, err := w.cpa.quotas(ctx, a)
		cancel()
		if err != nil {
			continue
		}
		w.mu.Lock()
		if state != w.quotas {
			w.mu.Unlock()
			return
		}
		now := time.Now()
		for _, q := range windows {
			if q.MeasuredAt.IsZero() || q.MeasuredAt.After(now.Add(time.Minute)) || now.Sub(q.MeasuredAt) > 5*time.Minute {
				continue
			}
			crossed := state.quota(accountKey(a), q.Key, q.Remaining, q.MeasuredAt, q.ResetsAt, thresholds)
			if len(crossed) > 0 {
				w.emit(alert{Type: "quota_threshold", Account: a.Name, ObservedAt: q.MeasuredAt,
					Text:    fmt.Sprintf("%s — %s: осталось %.2f%%, достигнуты пороги %v%%.", a.Name, q.Name, q.Remaining, crossed),
					Details: map[string]any{"window": q.Name, "remainingPercent": q.Remaining, "thresholds": crossed}})
			}
		}
		w.mu.Unlock()
	}
}
