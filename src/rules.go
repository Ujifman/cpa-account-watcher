package main

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

type rules struct {
	mu       sync.Mutex
	failures map[string]*failureWindow
	paused   map[string]bool
	quotas   map[quotaKey]quotaSample
}

type failureWindow struct {
	now time.Time
	ids map[string]time.Time
}

type quotaKey struct {
	account, window string
}

type quotaSample struct {
	remaining           float64
	observedAt, resetAt time.Time
}

func newRules() *rules {
	return &rules{
		failures: make(map[string]*failureWindow),
		paused:   make(map[string]bool),
		quotas:   make(map[quotaKey]quotaSample),
	}
}

// failure считает попытки в интервале (now-window, now], используя ID попытки.
func (r *rules) failure(now time.Time, account, requestID string, at time.Time, threshold int, window time.Duration) (count int, alert bool) {
	if account == "" || now.IsZero() || window <= 0 || threshold <= 0 {
		return 0, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	w := r.failures[account]
	if w == nil {
		w = &failureWindow{}
	}

	future := at.After(now)
	// Конкурентный вызов может принести более раннее значение часов уже после обработки нового.
	if now.Before(w.now) {
		now = w.now
	}
	w.now = now
	cutoff := now.Add(-window)
	_, duplicate := w.ids[requestID]
	for id, when := range w.ids {
		if !when.After(cutoff) {
			delete(w.ids, id)
		}
	}

	count = len(w.ids)
	if requestID == "" || at.IsZero() || future || !at.After(cutoff) || duplicate {
		if count == 0 {
			w.ids = nil
		}
		return count, false
	}

	if w.ids == nil {
		w.ids = make(map[string]time.Time)
	}
	r.failures[account] = w
	w.ids[requestID] = at
	return count + 1, count+1 == threshold
}

// pause принимает уже агрегированное состояние моделей. nil — неизвестный снимок.
func (r *rules) pause(account string, paused *bool) bool {
	if account == "" || paused == nil {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if !*paused {
		delete(r.paused, account)
		return false
	}
	wasPaused := r.paused[account]
	r.paused[account] = true
	return !wasPaused
}

// quota принимает свежий замер от адаптера; NaN или значение вне 0–100 означает неизвестный остаток.
// Нулевой resetAt означает, что источник не сообщил время сброса.
func (r *rules) quota(account, windowKey string, remaining float64, observedAt, resetAt time.Time, thresholds []int) []int {
	if account == "" || windowKey == "" || math.IsNaN(remaining) || remaining < 0 || remaining > 100 ||
		observedAt.IsZero() || (!resetAt.IsZero() && !observedAt.Before(resetAt)) {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	key := quotaKey{account, windowKey}
	prev, seen := r.quotas[key]
	if seen && !observedAt.After(prev.observedAt) {
		return nil
	}

	sameCycle := seen && (prev.resetAt.IsZero() || observedAt.Before(prev.resetAt))
	if sameCycle && resetAt.IsZero() {
		resetAt = prev.resetAt
	}
	r.quotas[key] = quotaSample{remaining, observedAt, resetAt}
	if !sameCycle {
		return nil
	}

	var crossed []int
	for _, threshold := range thresholds {
		if prev.remaining > float64(threshold) && remaining <= float64(threshold) {
			crossed = append(crossed, threshold)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(crossed)))
	return crossed
}

func validateThresholds(thresholds []int) error {
	if len(thresholds) > 10 {
		return fmt.Errorf("допустимо не более 10 порогов квоты")
	}

	var seen [101]bool
	for _, threshold := range thresholds {
		if threshold < 0 || threshold > 100 {
			return fmt.Errorf("порог квоты %d вне диапазона 0–100", threshold)
		}
		if seen[threshold] {
			return fmt.Errorf("порог квоты %d задан несколько раз", threshold)
		}
		seen[threshold] = true
	}
	return nil
}
