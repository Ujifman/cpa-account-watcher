package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsDestinationChangeDoesNotForwardStoredHeaders(t *testing.T) {
	initial := settings{ErrorThreshold: 5, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{
		{ID: "a", Name: "Original", Type: "json", URL: "https://first.example/hook", Headers: map[string]string{"Authorization": "Bearer fixture"}},
	}}
	next := initial
	next.Webhooks = []webhook{{ID: "a", Name: "Renamed", Type: "json"}}
	same, err := next.prepare(initial)
	if err != nil || same.Webhooks[0].Headers["Authorization"] != "Bearer fixture" {
		t.Fatalf("unchanged URL did not retain headers: %v", err)
	}
	next.Webhooks = []webhook{{ID: "a", Name: "Renamed", Type: "json", URL: "https://other.example/hook"}}
	if _, err = next.prepare(initial); err == nil {
		t.Fatal("changed URL allowed implicit reuse of secret headers")
	}
	next.Webhooks[0].Headers = map[string]string{}
	prepared, err := next.prepare(initial)
	if err != nil || len(prepared.Webhooks[0].Headers) != 0 {
		t.Fatalf("explicit header removal rejected: %v", err)
	}
}

func TestSettingsRejectsNullThreshold(t *testing.T) {
	var s settings
	if err := decodeJSON([]byte(`{"errorThreshold":1,"errorWindowSeconds":1,"quotaRemainingThresholds":[null],"webhooks":[]}`), &s); err == nil {
		t.Fatal("null threshold accepted as zero")
	}
}

func TestSaveRejectsOversizeMaterializedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := settings{ErrorThreshold: 5, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{}}
	if err := saveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	bytesBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Webhooks = []webhook{{ID: "a", Name: strings.Repeat("x", maxSettingsBytes)}}
	if err = saveSettings(path, s); err == nil {
		t.Fatal("oversize settings accepted")
	}
	bytesAfter, err := os.ReadFile(path)
	if err != nil || string(bytesBefore) != string(bytesAfter) {
		t.Fatalf("old file changed: %v", err)
	}
}

func TestRenamePreservesWorkerAndShutdownRejectsSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	w, err := newWatcher(path, &stubCPA{}, &stubDelivery{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	s := settings{ErrorThreshold: 5, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{
		{ID: "a", Name: "Original", Type: "json", URL: "https://hooks.example/notification"},
	}}
	if _, _, err = w.replace(s); err != nil {
		t.Fatal(err)
	}
	worker := w.targets["a"]
	s.Webhooks[0].Name = "Renamed"
	if _, _, err = w.replace(s); err != nil || w.targets["a"] != worker {
		t.Fatalf("rename replaced delivery queue: %v", err)
	}
	w.stop()
	s.ErrorThreshold = 12
	if _, status, err := w.replace(s); err == nil || status != 503 {
		t.Fatalf("save to stopped watcher: %d %v", status, err)
	}
	loaded, err := loadSettings(path)
	if err != nil || loaded.ErrorThreshold != 5 {
		t.Fatalf("rejected save changed disk settings: %v", err)
	}
}

func TestQuotaAtExactIntegerThresholdFromCPA(t *testing.T) {
	fraction := "0.08"
	c := newCPAWireTestClient(t, func(_ *http.Request) (int, string) {
		return 200, fmt.Sprintf(`{"groups":[{"displayName":"primary","buckets":[{"window":"daily","remainingFraction":%s}]}]}`, fraction)
	})
	a := observedAccount{Index: "idx", QuotaPlugin: "quota-plugin"}
	read := func() observedQuota {
		t.Helper()
		rows, err := c.quotas(context.Background(), a)
		if err != nil || len(rows) != 1 {
			t.Fatalf("quota snapshot: %v", err)
		}
		return rows[0]
	}
	state := newRules()
	q := read()
	if result := state.quota("a", q.Key, q.Remaining, q.MeasuredAt, time.Time{}, []int{7}); len(result) != 0 {
		t.Fatalf("unexpected first alert: %v", result)
	}
	fraction = "0.07000000000000002"
	q = read()
	if result := state.quota("a", q.Key, q.Remaining, q.MeasuredAt, time.Time{}, []int{7}); len(result) != 0 {
		t.Fatalf("alert above threshold: %v", result)
	}
	fraction = "0.07"
	q = read()
	if result := state.quota("a", q.Key, q.Remaining, q.MeasuredAt, time.Time{}, []int{7}); len(result) != 1 || result[0] != 7 {
		t.Fatalf("did not alert at exact integer threshold: %v, remaining %.18f", result, q.Remaining)
	}
}

func TestFailureUsesExecutionCompletionTime(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second)
	input := fmt.Sprintf(`{"RequestID":"r","AuthID":"a","RequestedAt":%q,"Latency":2000000000,"Failed":true,"Failure":{"StatusCode":503,"Body":"{\"error\":{\"code\":\"server_error\"}}"}}`, start.Format(time.RFC3339))
	event, ok := decodeUsage([]byte(input))
	if !ok || !event.At.Equal(start.Add(2*time.Second)) {
		t.Fatalf("unexpected failure time: %v", event.At)
	}
}

func TestFailureUsesAccountIDBeforeAnInconsistentIndex(t *testing.T) {
	src := &stubCPA{list: []observedAccount{{ID: "old", Index: "i", Name: "Old"}, {ID: "new", Index: "j", Name: "New"}}}
	out := &stubDelivery{alerts: make(chan sentAlert, 1)}
	w, err := newWatcher(filepath.Join(t.TempDir(), "settings.json"), src, out)
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	_, _, err = w.replace(settings{ErrorThreshold: 1, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{{Name: "test", Type: "json", URL: "https://hooks.example/notification"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.pollAccounts()
	w.observeFailure(observedFailure{AccountID: "new", AccountIndex: "i", RequestID: "r", At: time.Now()})
	select {
	case event := <-out.alerts:
		if event.Event.Account != "New" {
			t.Fatalf("misattributed to %q", event.Event.Account)
		}
	case <-time.After(time.Second):
		t.Fatal("no failure alert")
	}
}

func TestFailureBeforeFirstAccountSnapshotJoinsSameCounter(t *testing.T) {
	src := &stubCPA{list: []observedAccount{{ID: "known", Index: "i", Name: "Known"}}}
	out := &stubDelivery{alerts: make(chan sentAlert, 1)}
	w, err := newWatcher(filepath.Join(t.TempDir(), "settings.json"), src, out)
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	_, _, err = w.replace(settings{ErrorThreshold: 2, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{{Name: "test", Type: "json", URL: "https://hooks.example/notification"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.observeFailure(observedFailure{AccountIndex: "i", RequestID: "index-only", At: time.Now()})
	w.pollAccounts()
	w.observeFailure(observedFailure{AccountID: "known", AccountIndex: "i", RequestID: "with-id", At: time.Now()})
	select {
	case event := <-out.alerts:
		if event.Event.Account != "Known" || event.Event.Details["count"] != 2 {
			t.Fatalf("unexpected event: %+v", event.Event)
		}
	case <-time.After(time.Second):
		t.Fatal("observations in separate counters")
	}
}

func TestCredentialSnapshotKeepsValidRows(t *testing.T) {
	c := newCPAWireTestClient(t, func(_ *http.Request) (int, string) {
		return 200, `{"files":[{}, {"id":"good","name":"Observable account","cooldowns":[]}]}`
	})
	accounts, err := c.accounts(context.Background())
	if err != nil || len(accounts) != 1 || accounts[0].ID != "good" {
		t.Fatalf("valid account was lost: %v %v", accounts, err)
	}
}

func TestOnlyStructuredUpstreamRateLimitIsCounted(t *testing.T) {
	if !isAccountFailure(429, `{"error":{"code":"rate_limit_exceeded"}}`) || !isAccountFailure(429, `{"error":{"type":"rate_limit_error"}}`) {
		t.Fatal("structured upstream rate limit ignored")
	}
	if isAccountFailure(400, `{"error":{"code":"rate_limit_exceeded"}}`) || isAccountFailure(429, `too many requests`) {
		t.Fatal("ambiguous error counted as upstream rate limit")
	}
}
