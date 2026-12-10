package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stubCPA struct {
	list    []observedAccount
	windows []observedQuota
	err     error
}

func (s *stubCPA) accounts(context.Context) ([]observedAccount, error) { return s.list, s.err }
func (s *stubCPA) quotas(context.Context, observedAccount) ([]observedQuota, error) {
	return s.windows, s.err
}

type sentAlert struct {
	ID    string
	Event alert
}
type stubDelivery struct {
	alerts  chan sentAlert
	checked webhook
	lines   []string
}

func (s *stubDelivery) send(_ context.Context, w webhook, a alert) error {
	s.alerts <- sentAlert{w.ID, a}
	return nil
}
func (s *stubDelivery) test(_ context.Context, w webhook, lines []string) (string, string) {
	s.checked = w
	s.lines = lines
	return "accepted", ""
}

func TestSettingsAndTestConnection(t *testing.T) {
	src := &stubCPA{list: []observedAccount{{Name: "Second"}, {Name: "First"}}}
	out := &stubDelivery{}
	path := filepath.Join(t.TempDir(), "settings.json")
	w, err := newWatcher(path, src, out)
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()

	settingsPath := managementBase + "/settings"
	testPath := managementBase + "/test-connection"
	payload := []byte(`{"errorThreshold":2,"errorWindowSeconds":120,"quotaRemainingThresholds":[30,20,10],"webhooks":[{"id":"one","name":"One","type":"json","url":"https://hook.example/secret"},{"id":"two","name":"Two","type":"telegram","botToken":"12345:secret","chatId":"42"}]}`)
	saved := w.manage(managementRequest{"PUT", settingsPath, payload})
	if saved.StatusCode != 200 {
		t.Fatalf("save: %d %s", saved.StatusCode, saved.Body)
	}
	for _, raw := range [][]byte{saved.Body, w.manage(managementRequest{"GET", settingsPath, nil}).Body} {
		if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "https://") || strings.Contains(string(raw), "chatId") {
			t.Fatalf("secret in response: %s", raw)
		}
	}

	bad := w.manage(managementRequest{"PUT", settingsPath, []byte(`{"errorThreshold":9,"errorWindowSeconds":120,"quotaRemainingThresholds":[30,30],"webhooks":[]}`)})
	if bad.StatusCode != 400 {
		t.Fatalf("invalid input accepted: %d", bad.StatusCode)
	}
	current := w.manage(managementRequest{"GET", settingsPath, nil})
	if string(current.Body) != string(saved.Body) {
		t.Fatalf("invalid save changed config: %s", current.Body)
	}

	update := w.manage(managementRequest{"PUT", settingsPath, []byte(`{"errorThreshold":3,"errorWindowSeconds":180,"quotaRemainingThresholds":[],"webhooks":[{"id":"two","name":"Renamed","type":"telegram"}]}`)})
	if update.StatusCode != 200 {
		t.Fatalf("update: %d %s", update.StatusCode, update.Body)
	}
	loaded, err := loadSettings(path)
	if err != nil || len(loaded.Webhooks) != 1 || loaded.Webhooks[0].BotToken != "12345:secret" || loaded.ErrorThreshold != 3 {
		t.Fatalf("saved config not restored: %v", err)
	}

	request := managementRequest{"POST", testPath, []byte(`{"webhookId":"two"}`)}
	for _, test := range []struct {
		status string
		set    func()
	}{
		{"ok", func() {}}, {"empty", func() { src.list = nil }}, {"error", func() { src.err = errors.New("mock unavailable") }},
	} {
		test.set()
		result := w.manage(request)
		var summary testResult
		if result.StatusCode != 200 || json.Unmarshal(result.Body, &summary) != nil || summary.AccountRead.Status != test.status || summary.Delivery.Status != "accepted" || out.checked.ID != "two" {
			t.Fatalf("wrong Test Connection: %d %s", result.StatusCode, result.Body)
		}
		if test.status == "ok" && (len(out.lines) != 3 || out.lines[1] != "First" || out.lines[2] != "Second") {
			t.Fatalf("test did not include both account names")
		}
		if test.status != "ok" && (len(out.lines) != 1 || out.lines[0] != summary.AccountRead.Message) {
			t.Fatalf("read outcome missing from delivery")
		}
	}
	if result := w.manage(managementRequest{"POST", testPath, []byte(`{"webhookId":"one"}`)}); result.StatusCode != 404 {
		t.Fatalf("removed recipient is still usable: %d", result.StatusCode)
	}
}

func TestWatcherFansOutErrorsPausesAndQuota(t *testing.T) {
	paused := true
	now := time.Now()
	src := &stubCPA{list: []observedAccount{{ID: "a", Index: "0", Name: "First", Paused: &paused, QuotaPlugin: "mock"}},
		windows: []observedQuota{{Key: "weekly", Name: "Week", Remaining: 35, MeasuredAt: now.Add(-time.Second), ResetsAt: now.Add(time.Hour)}}}
	out := &stubDelivery{alerts: make(chan sentAlert, 10)}
	w, err := newWatcher(filepath.Join(t.TempDir(), "settings.json"), src, out)
	if err != nil {
		t.Fatal(err)
	}
	defer w.stop()
	_, _, err = w.replace(settings{ErrorThreshold: 1, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{30, 20, 10},
		Webhooks: []webhook{{ID: "one", Name: "One", Type: "json", URL: "https://one.example/hook"}, {ID: "two", Name: "Two", Type: "json", URL: "https://two.example/hook"}}})
	if err != nil {
		t.Fatal(err)
	}
	w.pollAccounts()
	w.pollAccounts()
	w.pollQuotas()
	src.windows[0].Remaining = 8
	src.windows[0].MeasuredAt = now
	w.pollQuotas()
	w.observeFailure(observedFailure{AccountID: "a", RequestID: "r", At: now})
	w.observeFailure(observedFailure{AccountID: "a", RequestID: "r", At: now})
	seen := map[string]bool{}
	for range 6 {
		select {
		case s := <-out.alerts:
			key := s.ID + ":" + s.Event.Type
			if s.Event.Account != "First" || seen[key] {
				t.Fatalf("unexpected event: %s %s", key, s.Event.Account)
			}
			seen[key] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("missing alerts, got %v", seen)
		}
	}
	for _, id := range []string{"one", "two"} {
		for _, kind := range []string{"account_errors", "models_paused", "quota_threshold"} {
			if !seen[id+":"+kind] {
				t.Errorf("missing %s event for %s", kind, id)
			}
		}
	}
	select {
	case s := <-out.alerts:
		t.Fatalf("duplicate alert: %s", s.Event.Type)
	default:
	}
}
