package main

import (
	"context"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	reportQuotaWorkers = 4
	reportTimeout      = 30 * time.Second
	reportQuotaTimeout = 10 * time.Second
)

type reportState uint8

const (
	reportUnknown reportState = iota
	reportAvailable
	reportUnavailable
	reportDisabled
)

type reportWindow struct {
	Name      string
	Remaining *float64
	ResetsAt  time.Time
}

type reportAccount struct {
	Name, Provider, Plan string
	State                reportState
	ModelsPaused         *bool
	Windows              []reportWindow
	ActiveUntil          time.Time
	ActiveUntilDateOnly  bool
}

type reportSnapshot struct {
	At             time.Time
	Accounts       []reportAccount
	AccountsFailed bool
}

func collectReport(ctx context.Context, source telemetry) reportSnapshot {
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()

	readCtx, done := context.WithTimeout(ctx, 10*time.Second)
	accounts, err := source.accounts(readCtx)
	failed := err != nil || readCtx.Err() != nil
	done()
	if failed {
		return reportSnapshot{At: time.Now().UTC(), AccountsFailed: true}
	}

	// A temporary cooldown is still worth reporting. Only exclude switched-off credentials.
	active := make([]observedAccount, 0, len(accounts))
	for _, a := range accounts {
		if a.State != reportDisabled {
			active = append(active, a)
		}
	}
	accounts = active
	s := reportSnapshot{Accounts: make([]reportAccount, len(accounts))}
	for i, a := range accounts {
		name := a.Email
		if name == "" {
			name = a.DisplayName
		}
		if name == "" && a.Name != a.ID && a.Name != a.Index {
			name = safeReportLabel(a.Name, 512)
		}
		if strings.TrimSpace(name) == "" {
			name = messageText("anonymous")
		}
		s.Accounts[i] = reportAccount{
			Name: name, Provider: safeReportLabel(a.Provider, 48), Plan: a.Plan, State: a.State,
			ModelsPaused: a.Paused, ActiveUntil: a.ActiveUntil, ActiveUntilDateOnly: a.ActiveUntilDateOnly,
		}
	}

	loadQuotas := func(ctx context.Context, a observedAccount) (reportQuotaData, error) {
		windows, err := source.quotas(ctx, a)
		return reportQuotaData{Windows: windows}, err
	}
	if richer, ok := source.(interface {
		reportQuotas(context.Context, observedAccount) (reportQuotaData, error)
	}); ok {
		loadQuotas = richer.reportQuotas
	}
	var workers sync.WaitGroup
	var next atomic.Int64
	for range min(len(accounts), reportQuotaWorkers) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(accounts) {
					return
				}
				a := accounts[i]
				if a.Index == "" {
					continue
				}
				quotaCtx, done := context.WithTimeout(ctx, reportQuotaTimeout)
				start := time.Now()
				data, err := loadQuotas(quotaCtx, a)
				finished := time.Now()
				ok := err == nil && quotaCtx.Err() == nil
				done()
				if !ok {
					continue
				}
				if data.Plan != "" {
					s.Accounts[i].Plan = data.Plan
				}
				for _, q := range data.Windows {
					window := reportWindow{Name: q.Name}
					if !q.MeasuredAt.Before(start) && !q.MeasuredAt.After(finished) {
						window.ResetsAt = q.ResetsAt
						if !q.RemainingUnknown && !math.IsNaN(q.Remaining) && q.Remaining >= 0 && q.Remaining <= 100 {
							window.Remaining = &q.Remaining
						}
					}
					s.Accounts[i].Windows = append(s.Accounts[i].Windows, window)
				}
			}
		})
	}
	workers.Wait()
	s.At = time.Now().UTC()
	for i := range s.Accounts {
		for j := range s.Accounts[i].Windows {
			q := &s.Accounts[i].Windows[j]
			if !q.ResetsAt.IsZero() && !q.ResetsAt.After(s.At) {
				q.Remaining = nil
				q.ResetsAt = time.Time{}
			}
		}
	}
	return s
}
