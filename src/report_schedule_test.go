package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

type reportTestInvocation struct {
	recipient scheduledRecipient
	slot      time.Time
}

func TestReportSchedulerStepsAndSkipsMissedSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Date(2026, 12, 10, 8, 58, 0, 0, time.UTC)
		now := start
		invocations := make(chan reportTestInvocation, 8)
		s := newReportSchedulerWithClock(t.Context(), func(_ context.Context, r scheduledRecipient, slot time.Time) {
			invocations <- reportTestInvocation{r, slot}
		}, func() time.Time { return now })
		defer s.stop()

		a := scheduledRecipient{ID: "a", Type: "telegram", Cron: "0 9 * * *", Timezone: "UTC"}
		b := scheduledRecipient{ID: "b", Type: "rocketchat", Cron: "2,4,10,12 9 * * *", Timezone: "UTC"}
		paused := a
		paused.ID, paused.Disabled = "paused", true
		s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{a, b, paused}})

		step := func(minutes int, want string) {
			t.Helper()
			now = start.Add(time.Duration(minutes) * time.Minute)
			s.step()
			synctest.Wait()
			if want == "" {
				select {
				case event := <-invocations:
					t.Fatalf("unexpected invocation: %s at %s", event.recipient.ID, event.slot)
				default:
				}
				return
			}
			select {
			case event := <-invocations:
				if event.recipient.ID != want || !event.slot.Equal(now) {
					t.Fatalf("got %s at %s, want %s at %s", event.recipient.ID, event.slot, want, now)
				}
			default:
				t.Fatalf("no invocation for %s at %s", want, now)
			}
		}
		step(1, "")
		step(2, "a")
		step(2, "")
		step(4, "b")
		step(13, "") // 09:11 после простоя, слоты 09:04 и 09:10 не воспроизводятся.
		step(14, "b")
		s.replace(reportSettings{})
		step(24*60+2, "")
	})
}

func TestReportSchedulerKeepsIDBusyUntilCanceledWorkReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
		now := start
		invocations := make(chan reportTestInvocation, 8)
		canceled := make(chan struct{})
		release := make(chan struct{})
		s := newReportSchedulerWithClock(t.Context(), func(ctx context.Context, r scheduledRecipient, slot time.Time) {
			invocations <- reportTestInvocation{r, slot}
			if r.Cron == "* * * * *" {
				<-ctx.Done()
				close(canceled)
				<-release
			}
		}, func() time.Time { return now })
		defer s.stop()
		defer func() {
			select {
			case <-release:
			default:
				close(release)
			}
		}()

		r := scheduledRecipient{ID: "same", Cron: "* * * * *", Timezone: "UTC"}
		replace := func() { s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}}) }
		step := func(minutes int, want bool) {
			t.Helper()
			now = start.Add(time.Duration(minutes) * time.Minute)
			s.step()
			synctest.Wait()
			select {
			case event := <-invocations:
				if !want || event.recipient != r || !event.slot.Equal(now) {
					t.Fatalf("unexpected invocation at %v (minute %d)", event.slot, minutes)
				}
			default:
				if want {
					t.Fatalf("no invocation at minute %d", minutes)
				}
			}
		}
		replace()
		step(1, true)
		replace()
		step(2, false)
		select {
		case <-canceled:
			t.Fatal("resaving identical configuration canceled needed work")
		default:
		}

		r.Cron = "*/2 * * * *"
		replace()
		synctest.Wait()
		select {
		case <-canceled:
		default:
			t.Fatal("replacing schedule did not cancel old work")
		}
		step(3, false)
		step(4, false)
		s.replace(reportSettings{})
		replace()
		step(6, false)
		close(release)
		synctest.Wait()
		step(6, false)
		step(8, true)
	})
}

func TestReportSchedulerTimerAndParentCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		invocations := make(chan time.Time, 2)
		canceled := make(chan struct{})
		s := newReportScheduler(parent, func(ctx context.Context, _ scheduledRecipient, slot time.Time) {
			invocations <- slot
			<-ctx.Done()
			close(canceled)
		})
		defer s.stop()
		r := scheduledRecipient{ID: "timer", Cron: "* * * * *", Timezone: "UTC"}
		s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}})
		time.Sleep(time.Minute)
		synctest.Wait()
		select {
		case slot := <-invocations:
			if want := start.Truncate(time.Minute).Add(time.Minute); !slot.Equal(want) {
				t.Fatalf("slot = %s, want %s", slot, want)
			}
		default:
			t.Fatal("timer did not start the report")
		}
		cancel()
		s.stop()
		select {
		case <-canceled:
		default:
			t.Fatal("parent cancellation did not reach running job")
		}
		s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}})
		time.Sleep(time.Minute)
		if len(invocations) != 0 {
			t.Fatal("stopped scheduler accepted replacement")
		}
	})
}

func TestReportSchedulerManualSendAtCronBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hold    time.Duration
		disable bool
		want    int
	}{
		{"finish within minute", 10 * time.Second, false, 1},
		{"minute expired", time.Minute, false, 0},
		{"schedule disabled", 10 * time.Second, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var slots []time.Time
				s := newReportScheduler(t.Context(), func(_ context.Context, _ scheduledRecipient, slot time.Time) {
					slots = append(slots, slot)
				})
				defer s.stop()
				r := scheduledRecipient{ID: "ops", Type: "telegram", Cron: "1 * * * *", Timezone: "Europe/Moscow"}
				s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}})
				s.mu.Lock()
				due := s.entries[r.ID].next
				_, ok := s.beginLocked(r, true)
				s.mu.Unlock()
				if !ok {
					t.Fatal("manual send did not start")
				}
				time.Sleep(time.Until(due) + tc.hold)
				synctest.Wait()
				overlap := len(slots) != 0
				if tc.disable {
					s.replace(reportSettings{})
				}
				s.finish(r.ID)
				synctest.Wait()
				time.Sleep(time.Second)
				synctest.Wait()
				if overlap || len(slots) != tc.want || (tc.want == 1 && !slots[0].Equal(due)) {
					t.Fatalf("manual overlap = %v, runs = %v, want %d at %v", overlap, slots, tc.want, due)
				}
			})
		})
	}
}

func TestReportSchedulerLateWakeDuringMatchingMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Date(2026, 12, 17, 5, 58, 0, 0, time.UTC)
		var slots []time.Time
		s := newReportSchedulerWithClock(t.Context(), func(_ context.Context, _ scheduledRecipient, slot time.Time) {
			slots = append(slots, slot)
		}, func() time.Time { return now })
		defer s.stop()
		r := scheduledRecipient{ID: "ops", Type: "rocketchat", Cron: "0,5 9 * * 1-5", Timezone: "Europe/Moscow"}
		s.replace(reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}})
		now = now.Add(7*time.Minute + 15*time.Second)
		s.step()
		synctest.Wait()
		s.step()
		synctest.Wait()
		if len(slots) != 1 || !slots[0].Equal(now.Truncate(time.Minute)) {
			t.Fatalf("expected only the current minute, got %v", slots)
		}
	})
}
