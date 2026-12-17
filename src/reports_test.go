package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReportBatchesShareBySlotAndCancelAbandonedRead(t *testing.T) {
	source := &blockingReportSource{started: make(chan struct{}, 2), release: make(chan struct{}), cancelled: make(chan struct{}, 1)}
	parent, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	b := &reportBatches{ctx: parent, source: source}
	slot := time.Now().Truncate(time.Minute)
	first, cancel := context.WithCancel(parent)
	reader := func(ctx context.Context, slot time.Time) <-chan bool {
		result := make(chan bool, 1)
		go func() { _, ok := b.read(ctx, slot); result <- ok }()
		return result
	}
	await := func(ch <-chan bool) bool {
		t.Helper()
		select {
		case got := <-ch:
			return got
		case <-time.After(time.Second):
			t.Fatal("report reader timed out")
			return false
		}
	}
	abandoned := reader(first, slot)
	select {
	case <-source.started:
	case <-time.After(time.Second):
		t.Fatal("report source did not start")
	}
	cancel()
	if await(abandoned) {
		t.Fatal("cancelled reader accepted snapshot")
	}
	select {
	case <-source.cancelled:
	case <-time.After(time.Second):
		t.Fatal("abandoned source query was not cancelled")
	}
	close(source.release)
	otherSlot := slot.Add(time.Minute)
	if !await(reader(parent, otherSlot)) || !await(reader(parent, otherSlot)) {
		t.Fatal("active readers did not get snapshot")
	}
	if reads := source.count.Load(); reads != 2 {
		t.Fatalf("expected one read per slot including the cancelled one, got %d", reads)
	}
	b.wg.Wait()
}

type blockingReportSource struct {
	started, release, cancelled chan struct{}
	count                       atomic.Int32
}

type manualReportSender struct {
	calls int
	chat  scheduledRecipient
}

func (s *manualReportSender) sendReport(_ context.Context, chat scheduledRecipient, pages []reportPage) error {
	s.calls++
	s.chat = chat
	if len(pages) == 0 || len(pages[0].PNG) == 0 {
		return os.ErrInvalid
	}
	return nil
}

func TestManualReportAndChatPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports.json")
	sender := &manualReportSender{}
	r := newScheduledReports(t.Context(), path, &stubCPA{}, sender)
	defer r.stop()
	w := &watcher{reports: r}
	request := func(method, route, body string, want int) string {
		t.Helper()
		resp := w.manage(managementRequest{method, route, []byte(body)})
		if resp.StatusCode != want || bytes.Contains(resp.Body, []byte("secret")) {
			t.Fatalf("%s %s: got %d, want %d", method, route, resp.StatusCode, want)
		}
		return string(resp.Body)
	}
	const chat = `"id":"ops","name":"Ops","type":"telegram","cron":"0 9 * * *"`
	const send = `{"recipientId":"ops"}`
	active := request("PUT", reportSettingsRoute, `{"enabled":false,"recipients":[{`+chat+`,"chatId":"42","botToken":"123:secret"}]}`, 200)
	if strings.Contains(active, `"nextRun":""`) || strings.Contains(active, `"enabled"`) {
		t.Fatal("legacy flag affected the active chat")
	}
	request("GET", reportSendRoute, "", 405)
	request("POST", reportSendRoute, `{"recipientId":"ops","chatId":"99"}`, 400)
	request("POST", reportSendRoute, `{"recipientId":"missing"}`, 404)
	request("POST", reportSendRoute, send, 200)
	if sender.calls != 1 || sender.chat.ChatID != "42" {
		t.Fatal("manual send did not use only the saved chat")
	}
	paused := request("PUT", reportSettingsRoute, `{"recipients":[{`+chat+`,"disabled":true}]}`, 200)
	if !strings.Contains(paused, `"nextRun":""`) || !strings.Contains(paused, `"disabled":true`) {
		t.Fatal("paused chat still has a next run")
	}
	saved, err := loadReportSettings(path)
	if err != nil || len(saved.Recipients) != 1 || !saved.Recipients[0].Disabled || saved.Recipients[0].BotToken != "123:secret" {
		t.Fatal("paused chat or its token did not survive reload")
	}
	request("POST", reportSendRoute, send, 409)
	resumed := request("PUT", reportSettingsRoute, `{"recipients":[{`+chat+`,"disabled":false}]}`, 200)
	if strings.Contains(resumed, `"nextRun":""`) || sender.calls != 1 {
		t.Fatal("pause or resume did not take effect")
	}
	request("POST", reportSendRoute, send, 200)
	if sender.calls != 2 || sender.chat.BotToken != "123:secret" {
		t.Fatal("resumed chat did not use saved credentials")
	}
}

func TestManualReportBlocksDuplicateAndCancelsOnPause(t *testing.T) {
	source := &blockingReportSource{started: make(chan struct{}, 1), release: make(chan struct{}), cancelled: make(chan struct{}, 1)}
	sender := &manualReportSender{}
	r := newScheduledReports(t.Context(), filepath.Join(t.TempDir(), "reports.json"), source, sender)
	defer r.stop()
	const config = `{"enabled":false,"recipients":[{"id":"ops","name":"Ops","type":"telegram","cron":"0 9 * * *","chatId":"42","botToken":"123:secret"}]}`
	save := func(body string) {
		t.Helper()
		if resp := r.manage(managementRequest{"PUT", reportSettingsRoute, []byte(body)}); resp.StatusCode != 200 {
			t.Fatalf("unexpected save status %d", resp.StatusCode)
		}
	}
	save(config)
	req := managementRequest{"POST", reportSendRoute, []byte(`{"recipientId":"ops"}`)}
	done := make(chan int, 1)
	go func() { done <- r.sendNow(req).StatusCode }()
	select {
	case <-source.started:
	case <-time.After(2 * time.Second):
		t.Fatal("manual read never started")
	}
	if r.sendNow(req).StatusCode != 409 {
		t.Fatal("duplicate send accepted")
	}
	save(strings.Replace(config, `"id":"ops"`, `"id":"ops","disabled":true`, 1))
	select {
	case code := <-done:
		if code != 409 || sender.calls != 0 {
			t.Fatal("paused chat sent a report")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pause did not stop the manual read")
	}
}

func (s *blockingReportSource) accounts(ctx context.Context) ([]observedAccount, error) {
	s.count.Add(1)
	s.started <- struct{}{}
	select {
	case <-s.release:
		return nil, nil
	case <-ctx.Done():
		s.cancelled <- struct{}{}
		return nil, ctx.Err()
	}
}

func (*blockingReportSource) quotas(context.Context, observedAccount) ([]observedQuota, error) {
	return nil, nil
}

func TestReportManagement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reports.json")
	r := newScheduledReports(context.Background(), path, nil, nil)
	t.Cleanup(r.stop)
	w := &watcher{reports: r, cfg: settings{ErrorThreshold: 9, ErrorWindowSeconds: 30}}
	reportPath := "/v0/management" + reportSettingsRoute
	get := func(route string) managementResponse { return w.manage(managementRequest{Method: "GET", Path: route}) }
	put := func(input string) managementResponse {
		return w.manage(managementRequest{Method: "PUT", Path: reportPath, Body: []byte(input)})
	}
	initial := get(reportPath)
	if initial.StatusCode != 200 || bytes.Contains(initial.Body, []byte(`"enabled":`)) || !bytes.Contains(initial.Body, []byte(`"recipients":[]`)) {
		t.Fatalf("unexpected defaults: %s", initial.Body)
	}
	alertPath := managementBase + "/settings"
	oldAlerts := get(alertPath)
	good := `{"enabled":false,"recipients":[{"id":"test","name":"Ops","type":"rocketchat","cron":"0 9 * * 1-5","timezone":"Europe/Moscow","serverUrl":"https://first.example.invalid","roomId":"dev","userId":"svc","authToken":"fixture-secret"}]}`
	resp := put(good)
	if resp.StatusCode != 200 || bytes.Contains(resp.Body, []byte("fixture-secret")) {
		t.Fatalf("report save rejected or secret exposed: HTTP %d", resp.StatusCode)
	}
	oldReports := get(reportPath)
	invalid := []string{
		`null`,
		`{"enabled":true,"recipients":null}`,
		strings.Replace(good, "0 9 * * 1-5", "* * * * * *", 1),
		strings.Replace(strings.Replace(good, "first.example.invalid", "second.example.invalid", 1), `,"authToken":"fixture-secret"`, "", 1),
	}
	for i, input := range invalid {
		if got := put(input); got.StatusCode != 400 {
			t.Fatalf("invalid update %d returned %d, want 400", i, got.StatusCode)
		}
		if current := get(reportPath); !bytes.Equal(current.Body, oldReports.Body) {
			t.Fatalf("invalid update %d changed report settings", i)
		}
	}
	cfg, err := loadReportSettings(path)
	if err != nil || len(cfg.Recipients) != 1 || cfg.Recipients[0].AuthToken != "fixture-secret" {
		t.Fatal("restart would not restore previous report settings")
	}
	if current := get(alertPath); !bytes.Equal(current.Body, oldAlerts.Body) {
		t.Fatal("report update changed alert settings")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("report update wrote alert settings")
	}
	r.stop()
	if resp := put(`{"enabled":false,"recipients":[]}`); resp.StatusCode != 503 {
		t.Fatalf("save after stop returned %d", resp.StatusCode)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !json.Valid(raw) || bytes.Contains(raw, []byte(`"enabled"`)) || !bytes.Contains(raw, []byte("fixture-secret")) {
		t.Fatal("stopped update changed report settings")
	}
}

func TestLegacyReportScheduleOnStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reports.json")
	const legacy = `{"enabled":false,"recipients":[
		{"id":"active","name":"Ops","type":"telegram","cron":"00 19 * * *","timezone":"Europe/Moscow","chatId":"42","botToken":"123:fixture"},
		{"id":"paused","name":"Paused","type":"telegram","cron":"00 19 * * *","timezone":"Europe/Moscow","chatId":"43","botToken":"123:fixture","disabled":true}
	]}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadReportSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 15, 59, 0, 0, time.UTC)
	s := newReportSchedulerWithClock(t.Context(), nil, func() time.Time { return now })
	defer s.stop()
	s.replace(cfg)
	entry := s.entries["active"]
	if len(s.entries) != 1 || entry == nil || !entry.next.Equal(now.Add(time.Minute)) {
		t.Fatal("expected only the active chat at 19:00 Moscow time")
	}
	public, err := json.Marshal(cfg.public(now))
	if err != nil || !bytes.Contains(public, []byte(`"nextRun":"2026-12-17T19:00:00+03:00"`)) ||
		bytes.Count(public, []byte(`"nextRun":""`)) != 1 {
		t.Fatal("public schedule does not match the scheduler")
	}
	s.replace(reportSettings{})
	if len(s.entries) != 0 || s.step() != 0 {
		t.Fatal("empty list left scheduled work behind")
	}
}
