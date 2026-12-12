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
	if initial.StatusCode != 200 || !bytes.Contains(initial.Body, []byte(`"enabled":false`)) || !bytes.Contains(initial.Body, []byte(`"recipients":[]`)) {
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
	if err != nil || !json.Valid(raw) || !bytes.Contains(raw, []byte("fixture-secret")) {
		t.Fatal("stopped update changed report settings")
	}
}
