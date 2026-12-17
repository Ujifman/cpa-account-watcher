//go:build cpa_integration

package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCPAIntegration(t *testing.T) {
	binary, plugin := os.Getenv("CPA_TEST_BINARY"), os.Getenv("CPA_TEST_PLUGIN")
	if binary == "" || plugin == "" {
		t.Fatal("CPA_TEST_BINARY and CPA_TEST_PLUGIN are required")
	}
	dir := t.TempDir()
	pluginsRoot := filepath.Join(dir, "installed plugins")
	var store *httptest.Server
	pluginConfig := "  configs:\n    account-watcher:\n      enabled: true\n"
	if releaseDir := os.Getenv("CPA_TEST_RELEASE_DIR"); releaseDir != "" {
		store = releaseStoreFixture(t, releaseDir)
		pluginConfig = fmt.Sprintf("  store-sources:\n  - %q\n", store.URL+"/registry.json")
	} else {
		pluginDir := filepath.Join(pluginsRoot, "linux", runtime.GOARCH)
		if err := os.MkdirAll(pluginDir, 0700); err != nil {
			t.Fatal(err)
		}
		shared, err := os.ReadFile(plugin)
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(pluginDir, "account-watcher.so"), shared)
	}

	var primaryHits, fallbackHits, failedTargetHits atomic.Int32
	upstream := func(primary bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
				http.NotFound(w, r)
				return
			}
			if primary {
				primaryHits.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":{"message":"upstream temporarily overloaded","type":"server_error","code":"server_error"}}`)
				return
			}
			fallbackHits.Add(1)
			var request struct{ Stream bool }
			_ = json.NewDecoder(r.Body).Decode(&request)
			if request.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"id\":\"chunk-fixture\",\"object\":\"chat.completion.chunk\",\"created\":1677652288,\"model\":\"kimi-k2.5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"stream-fixture\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				return
			}
			fmt.Fprint(w, `{"id":"chatcmpl-fixture","object":"chat.completion","created":1677652288,"model":"kimi-k2.5","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
		}))
	}
	primary, fallback := upstream(true), upstream(false)
	defer primary.Close()
	defer fallback.Close()

	events := make(chan alert, 20)
	hooks := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			failedTargetHits.Add(1)
			w.WriteHeader(503)
			return
		}
		var event alert
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Errorf("bad webhook payload: %v", err)
			w.WriteHeader(400)
			return
		}
		events <- event
		w.WriteHeader(204)
	}))
	defer hooks.Close()
	cert := filepath.Join(dir, "hooks.pem")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	reports := setupReportFixture(t, base)
	certs := append(reports.certs, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: hooks.Certificate().Raw})...)
	if store != nil {
		certs = append(certs, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: store.Certificate().Raw})...)
	}
	writeFixture(t, cert, certs)
	cfgPath := filepath.Join(dir, "service.yaml")
	writeFixture(t, cfgPath, []byte(fmt.Sprintf(`server:
  host: "127.0.0.1"
  port: %d
management:
  secret-key: "fixture-management"
  disable-control-panel: true
oauth:
  auth-dir: %q
access:
  api-keys: ["fixture-client"]
routing:
  strategy: fill-first
  retry:
    request-retry: 0
  cooldown:
    transient-error-cooldown-seconds: 45
observability:
  usage:
    usage-statistics-enabled: true
plugins:
  enabled: true
  dir: %q
%s
`, port, filepath.Join(dir, "auth"), pluginsRoot, pluginConfig)))
	authDir := filepath.Join(dir, "auth")
	if err := os.MkdirAll(authDir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(authDir, "primary.json"), []byte(fmt.Sprintf(`{"type":"kimi","email":"primary@example.invalid","access_token":"fixture-primary","base_url":%q,"priority":10,"expired":"2099-12-01T00:00:00Z"}`, primary.URL+"/v1")))
	writeFixture(t, filepath.Join(authDir, "fallback.json"), []byte(fmt.Sprintf(`{"type":"kimi","email":"fallback@example.invalid","access_token":"fixture-fallback","base_url":%q,"priority":0,"expired":"2099-12-01T00:00:00Z"}`, fallback.URL+"/v1")))
	dataDir := filepath.Join(pluginsRoot, "data", pluginID)
	var stop func()
	start := func() {
		logfile, err := os.CreateTemp(dir, "cpa-*.log")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, "-config", cfgPath)
		cmd.Dir = dir
		for _, variable := range os.Environ() {
			if !strings.HasPrefix(variable, "ACCOUNT_WATCHER_") && !strings.HasPrefix(variable, "MANAGEMENT_PASSWORD=") {
				cmd.Env = append(cmd.Env, variable)
			}
		}
		cmd.Env = append(cmd.Env, "SSL_CERT_FILE="+cert, "HTTPS_PROXY="+reports.proxy.URL, "NO_PROXY=127.0.0.1,localhost")
		cmd.Stdout, cmd.Stderr = logfile, logfile
		if err = cmd.Start(); err != nil {
			logfile.Close()
			t.Fatal(err)
		}
		stop = func() {
			_ = cmd.Process.Signal(os.Interrupt)
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			_ = logfile.Close()
			if t.Failed() {
				raw, _ := os.ReadFile(logfile.Name())
				t.Logf("CPA: %s", raw)
			}
		}
	}
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	start()
	if store != nil && installReleaseFixture(t, base, store.URL+"/registry.json") {
		stop()
		stop = nil
		start()
	}
	settingsPath := "/v0/management" + managementBase + "/settings"
	connectionPath := "/v0/management" + connectionRoute
	testPath := "/v0/management" + managementBase + "/test-connection"
	reportPath := "/v0/management" + reportSettingsRoute
	sc, raw := waitForCPA(t, base, settingsPath)
	if sc != 200 {
		t.Fatalf("plugin settings route: %d %s", sc, raw)
	}
	if expected := os.Getenv("RELEASE_VERSION"); expected != "" {
		sc, body := waitForCPA(t, base, "/v0/management/plugins")
		var list struct {
			Plugins []struct {
				ID       string
				Metadata struct{ Version string }
			}
		}
		if sc != 200 || json.Unmarshal(body, &list) != nil || len(list.Plugins) != 1 ||
			list.Plugins[0].ID != pluginID || list.Plugins[0].Metadata.Version != expected {
			t.Fatalf("CPA did not report release version %s (status %d): %.500s", expected, sc, body)
		}
	}
	if sc, _ = cpaRequest(t, base, "GET", settingsPath, "", nil); sc != 401 && sc != 403 {
		t.Fatalf("protected router returned %d without a key", sc)
	}
	if sc, _ = cpaRequest(t, base, "GET", reportPath, "", nil); sc != 401 && sc != 403 {
		t.Fatalf("protected reports route returned %d without a key", sc)
	}
	if sc, _ = cpaRequest(t, base, "PUT", connectionPath, "", []byte(`{"clear":true}`)); sc != 401 && sc != 403 {
		t.Fatalf("protected connection route returned %d without a key", sc)
	}
	if sc, raw = cpaRequest(t, base, "GET", connectionPath, "fixture-management", nil); sc != 200 || !bytes.Contains(raw, []byte(`"missing"`)) {
		t.Fatalf("expected unconfigured connection, status %d", sc)
	}
	var detected struct{ URL string }
	if json.Unmarshal(raw, &detected) != nil || detected.URL != base {
		t.Fatalf("detected Management API %q, want %q", detected.URL, base)
	}
	// Verify a fresh store installation against CPA itself, then use the
	// local proxy for the simulated quota providers in the report tests.
	saveConnection := func(address string) {
		t.Helper()
		body, _ := json.Marshal(connectionSettings{Key: "fixture-management", URL: address})
		sc, raw := cpaRequest(t, base, "PUT", connectionPath, "fixture-management", body)
		if sc != 200 || !bytes.Contains(raw, []byte(`"settings"`)) || bytes.Contains(raw, []byte("fixture-management")) {
			t.Fatalf("could not save the background key privately, status %d", sc)
		}
	}
	saveConnection(base)
	savedConnection, err := os.ReadFile(filepath.Join(dataDir, connectionFile))
	if err != nil || bytes.Contains(savedConnection, []byte(base)) {
		t.Fatal("automatic listener must stay unpinned")
	}
	saveConnection(reports.management.URL)
	sc, raw = cpaRequest(t, base, "GET", reportPath, "fixture-management", nil)
	if sc != 200 || !bytes.Contains(raw, []byte(`"enabled":false`)) || !bytes.Contains(raw, []byte(`"recipients":[]`)) {
		t.Fatalf("reports not disabled by default: %d %s", sc, raw)
	}
	sc, raw = cpaRequest(t, base, "PUT", reportPath, "fixture-management", reports.configuration(false))
	checkReportSave(t, sc, raw)
	if sc, raw = cpaRequest(t, base, "GET", resourcePath, "", nil); sc != 200 || !bytes.Contains(raw, []byte("Test Connection")) {
		t.Fatalf("plugin page: %d %s", sc, raw)
	}
	telegram := settings{ErrorThreshold: 1, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{
		{Name: "Telegram", Type: "telegram", ChatID: "-10042", BotToken: "111:fixture-token"}}}
	body, _ := json.Marshal(telegram)
	sc, raw = cpaRequest(t, base, "PUT", settingsPath, "fixture-management", body)
	var savedAlerts publicSettings
	if sc != 200 || json.Unmarshal(raw, &savedAlerts) != nil || len(savedAlerts.Webhooks) != 1 || savedAlerts.Webhooks[0].ID == "" {
		t.Fatalf("Telegram recipient save failed: %d", sc)
	}
	body, _ = json.Marshal(map[string]string{"webhookId": savedAlerts.Webhooks[0].ID})
	sc, raw = cpaRequest(t, base, "POST", testPath, "fixture-management", body)
	var result testResult
	if sc != 200 || json.Unmarshal(raw, &result) != nil || result.Delivery.Status != "accepted" || len(result.AccountRead.Names) != 2 {
		t.Fatalf("Telegram alert test failed: %d %s", sc, raw)
	}
	cfg := settings{ErrorThreshold: 1, ErrorWindowSeconds: 60, QuotaRemainingThresholds: []int{}, Webhooks: []webhook{
		{ID: "fail", Name: "Failing hook", Type: "json", URL: hooks.URL + "/fail"},
		{ID: "ok", Name: "Healthy hook", Type: "json", URL: hooks.URL + "/ok"}}}
	cfgJSON, _ := json.Marshal(cfg)
	if sc, raw = cpaRequest(t, base, "PUT", settingsPath, "fixture-management", cfgJSON); sc != 200 || bytes.Contains(raw, []byte(hooks.URL)) {
		t.Fatalf("settings save: %d %s", sc, raw)
	}
	for _, file := range []string{"settings.json", "reports.json", connectionFile} {
		if info, err := os.Stat(filepath.Join(dataDir, file)); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("private file %s missing or permissions incorrect in %s: %v", file, dataDir, err)
		}
	}
	if sc, raw = cpaRequest(t, base, "POST", testPath, "fixture-management", []byte(`{"webhookId":"ok"}`)); sc != 200 {
		t.Fatalf("test connection: %d %s", sc, raw)
	}
	var report testResult
	if err = json.Unmarshal(raw, &report); err != nil || report.AccountRead.Status != "ok" || len(report.AccountRead.Names) != 2 || report.Delivery.Status != "accepted" {
		t.Fatalf("test report: %s %v", raw, err)
	}
	select {
	case event := <-events:
		if event.Type != "test" {
			t.Fatalf("expected test event, got %s", event.Type)
		}
		for _, name := range report.AccountRead.Names {
			if !strings.Contains(event.Text, name) {
				t.Fatalf("missing account name in test event: %q", name)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("test webhook missing")
	}
	if failedTargetHits.Load() != 0 {
		t.Fatal("Test Connection sent to a different recipient")
	}

	// Allow the first account poll to map usage identities to their display names.
	time.Sleep(2500 * time.Millisecond)
	chat := []byte(`{"model":"kimi-k2.5","messages":[{"role":"user","content":"ping"}]}`)
	if sc, raw = cpaRequest(t, base, "POST", "/v1/chat/completions", "fixture-client", chat); sc != 200 || !bytes.Contains(raw, []byte("chatcmpl-fixture")) {
		t.Fatalf("failover response: %d %s", sc, raw)
	}
	if primaryHits.Load() == 0 || fallbackHits.Load() == 0 {
		t.Fatalf("did not exercise failover: %d → %d", primaryHits.Load(), fallbackHits.Load())
	}
	got := map[string]alert{}
	deadline := time.After(25 * time.Second)
	for len(got) < 2 {
		select {
		case event := <-events:
			if event.Type == "account_errors" || event.Type == "models_paused" {
				got[event.Type] = event
			}
		case <-deadline:
			_, snap := cpaRequest(t, base, "GET", "/v8/management/credentials", "fixture-management", nil)
			t.Fatalf("expected error and model pause alerts, got %v; credentials: %s", got, snap)
		}
	}
	if got["account_errors"].Account != got["models_paused"].Account {
		t.Fatalf("alerts attributed to different accounts: %+v", got)
	}
	if failedTargetHits.Load() == 0 {
		t.Fatal("failing webhook did not run")
	}
	stop()
	stop = nil
	start()
	if sc, raw = waitForCPA(t, base, settingsPath); sc != 200 || !bytes.Contains(raw, []byte("Healthy hook")) {
		t.Fatalf("configuration did not survive restart: %d %s", sc, raw)
	}
	sc, raw = cpaRequest(t, base, "GET", reportPath, "fixture-management", nil)
	checkReportSave(t, sc, raw)
	if !bytes.Contains(raw, []byte("Healthy room")) || !bytes.Contains(raw, []byte(`"enabled":false`)) {
		t.Fatalf("scheduled reports settings did not survive restart: %d", sc)
	}
	if reports.quota.Load() != 0 {
		t.Fatal("disabled reports should not collect quotas when alert thresholds are empty")
	}
	time.Sleep(2500 * time.Millisecond)
	primaryBefore, fallbackBefore := primaryHits.Load(), fallbackHits.Load()
	streaming := []byte(`{"model":"kimi-k2.5","stream":true,"messages":[{"role":"user","content":"ping"}]}`)
	if sc, raw = cpaRequest(t, base, "POST", "/v1/chat/completions", "fixture-client", streaming); sc != 200 || !bytes.Contains(raw, []byte("stream-fixture")) {
		t.Fatalf("streaming failover response: %d %s", sc, raw)
	}
	if primaryHits.Load() == primaryBefore || fallbackHits.Load() == fallbackBefore {
		t.Fatal("did not exercise streaming failover")
	}
	select {
	case event := <-events:
		if event.Type != "account_errors" || event.Account != got["account_errors"].Account {
			t.Fatalf("unexpected streaming alert: %+v", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("streaming failure was not attributed")
	}
	invalid := bytes.Replace(reports.configuration(true), []byte(`"cron":"* * * * *"`), []byte(`"cron":"* * * * * *"`), 1)
	if sc, _ = cpaRequest(t, base, "PUT", reportPath, "fixture-management", invalid); sc != 400 {
		t.Fatalf("invalid cron returned %d, want 400", sc)
	}
	sc, raw = cpaRequest(t, base, "GET", reportPath, "fixture-management", nil)
	if sc != 200 || !bytes.Contains(raw, []byte(`"enabled":false`)) {
		t.Fatal("invalid update changed the active schedule")
	}
	sc, raw = cpaRequest(t, base, "PUT", reportPath, "fixture-management", reports.configuration(true))
	checkReportSave(t, sc, raw)
	reports.expectReports(t)
	reports.manual.Store(true)

	// Ручной запуск должен работать и при выключенном общем расписании.
	sc, raw = cpaRequest(t, base, "PUT", reportPath, "fixture-management", reports.configuration(false))
	checkReportSave(t, sc, raw)
	var saved struct {
		Recipients []publicScheduledRecipient `json:"recipients"`
	}
	if json.Unmarshal(raw, &saved) != nil || len(saved.Recipients) != 3 {
		t.Fatal("cannot read manual report recipients")
	}
	sendPath := "/v0/management" + reportSendRoute
	body, _ = json.Marshal(map[string]string{"recipientId": saved.Recipients[2].ID})
	if sc, _ := cpaRequest(t, base, "POST", sendPath, "", body); sc != 401 && sc != 403 {
		t.Fatalf("manual send without authorization: %d", sc)
	}
	sc, raw = cpaRequest(t, base, "POST", sendPath, "fixture-management", body)
	if sc != 200 || !bytes.Contains(raw, []byte(`"sent":true`)) || len(reports.telegram) != 1 || len(reports.rocketChat) != 0 || reports.quota.Load() != 4 {
		t.Fatalf("manual PNG: status %d, telegram %d, rocket %d, quota reads %d", sc, len(reports.telegram), len(reports.rocketChat), reports.quota.Load())
	}
	if caption := <-reports.telegram; !strings.Contains(caption, "Аккаунтов 2") || !strings.Contains(caption, "без квот 0") {
		t.Fatal("manual report included a disabled account or missed the refreshed quota")
	}
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func cpaRequest(t *testing.T, base, method, path, key string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 50 * time.Second}).Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, raw
}
func waitForCPA(t *testing.T, base, path string) (int, []byte) {
	t.Helper()
	var status int
	var raw []byte
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); {
		status, raw = cpaRequest(t, base, "GET", path, "fixture-management", nil)
		if status == 200 {
			return status, raw
		}
		time.Sleep(200 * time.Millisecond)
	}
	return status, raw
}
