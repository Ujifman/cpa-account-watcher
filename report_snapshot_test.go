package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

type reportTestSource struct {
	list    []observedAccount
	listErr error
	read    func(context.Context, observedAccount) ([]observedQuota, error)
}

func (s reportTestSource) accounts(context.Context) ([]observedAccount, error) {
	return s.list, s.listErr
}

func (s reportTestSource) quotas(ctx context.Context, a observedAccount) ([]observedQuota, error) {
	return s.read(ctx, a)
}

func TestCollectReportPartialQuotas(t *testing.T) {
	source := reportTestSource{
		list: []observedAccount{
			{Name: "Первый", Index: "first", QuotaPlugin: "mock", State: reportAvailable},
			{Name: "Второй", Index: "failure", QuotaPlugin: "mock"},
			{Name: "Третий"},
		},
		read: func(ctx context.Context, a observedAccount) ([]observedQuota, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("quota request without deadline")
			}
			if a.Index == "failure" {
				return nil, errors.New("private quota error")
			}
			if a.Index != "first" {
				t.Errorf("quota requested for account without provider: %v", a)
			}
			now := time.Now()
			return []observedQuota{
				{Name: "Недельное", Remaining: 55, MeasuredAt: now, ResetsAt: now.Add(time.Hour)},
				{Name: "Часовое", Remaining: 0, MeasuredAt: now},
				{Name: "Устаревшее", Remaining: 9, MeasuredAt: now.Add(-time.Hour), ResetsAt: now.Add(time.Hour)},
				{Name: "Будущее", Remaining: 8, MeasuredAt: now.Add(time.Hour)},
				{Name: "Истёкшее", Remaining: 0, MeasuredAt: now, ResetsAt: now.Add(-time.Second)},
				{Name: "Сброс без процентов", RemainingUnknown: true, MeasuredAt: now, ResetsAt: now.Add(time.Hour)},
				{Name: "Некорректное", Remaining: math.NaN(), MeasuredAt: now},
			}, nil
		},
	}
	s := collectReport(context.Background(), source)
	if s.AccountsFailed || len(s.Accounts) != 3 || len(s.Accounts[0].Windows) != 7 ||
		len(s.Accounts[1].Windows) != 0 || len(s.Accounts[2].Windows) != 0 {
		t.Fatalf("snapshot = %+v", s)
	}
	a := s.Accounts[0]
	if a.Name != "Первый" || a.State != reportAvailable {
		t.Fatalf("account = %+v", a)
	}
	for i, want := range []float64{55, 0} {
		if p := a.Windows[i].Remaining; p == nil || *p != want {
			t.Errorf("window %d = %+v, want %v", i, a.Windows[i], want)
		}
	}
	for _, w := range a.Windows[2:] {
		if w.Remaining != nil {
			t.Errorf("unavailable measurement reported: %+v", w)
		}
	}
	if !a.Windows[0].ResetsAt.After(s.At) || !a.Windows[1].ResetsAt.IsZero() ||
		!a.Windows[2].ResetsAt.IsZero() || !a.Windows[4].ResetsAt.IsZero() || !a.Windows[5].ResetsAt.After(s.At) {
		t.Fatalf("unexpected resets: %+v", a.Windows)
	}
}

func TestCollectReportMissingAccountList(t *testing.T) {
	for _, err := range []error{nil, errors.New("private credentials error")} {
		s := collectReport(context.Background(), reportTestSource{listErr: err})
		if s.At.IsZero() || s.AccountsFailed != (err != nil) || len(s.Accounts) != 0 {
			t.Fatalf("snapshot = %+v, list error = %v", s, err)
		}
	}
}

func TestCollectReportBoundsParallelismAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active, calls atomic.Int32
	entered := make(chan struct{}, 20)
	source := reportTestSource{list: make([]observedAccount, cap(entered))}
	for i := range source.list {
		source.list[i] = observedAccount{Name: fmt.Sprint(i), Index: fmt.Sprint(i), QuotaPlugin: "mock"}
	}
	source.read = func(ctx context.Context, _ observedAccount) ([]observedQuota, error) {
		calls.Add(1)
		if n := active.Add(1); n > reportQuotaWorkers {
			t.Errorf("too many concurrent quota calls: %d", n)
		}
		defer active.Add(-1)
		entered <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done := make(chan reportSnapshot, 1)
	go func() { done <- collectReport(ctx, source) }()
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for range reportQuotaWorkers {
		select {
		case <-entered:
		case <-timeout.C:
			t.Fatal("quota workers did not start concurrently")
		}
	}
	cancel()
	select {
	case s := <-done:
		if calls.Load() != reportQuotaWorkers || len(s.Accounts) != len(source.list) || s.AccountsFailed {
			t.Fatalf("calls = %d, snapshot = %+v", calls.Load(), s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("collector did not stop after cancellation")
	}
}
