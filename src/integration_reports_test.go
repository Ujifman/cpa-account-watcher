//go:build cpa_integration

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type reportFixture struct {
	rocket, management, proxy *httptest.Server
	certs                     []byte
	telegram, rocketChat      chan string
	quota, failed             atomic.Int32
	manual                    atomic.Bool
}

func setupReportFixture(t *testing.T, base string) *reportFixture {
	t.Helper()
	f := &reportFixture{telegram: make(chan string, 8), rocketChat: make(chan string, 8)}
	readPNG := func(w http.ResponseWriter, r *http.Request, name string) bool {
		r.Body = http.MaxBytesReader(w, r.Body, 11_000_000)
		if err := r.ParseMultipartForm(11_000_000); err != nil {
			t.Errorf("report form: %v", err)
			return false
		}
		defer r.MultipartForm.RemoveAll()
		file, h, err := r.FormFile(name)
		if err != nil {
			t.Errorf("report file: %v", err)
			return false
		}
		defer file.Close()
		img, err := png.Decode(file)
		if err != nil || img.Bounds().Dx() < 500 || h.Header.Get("Content-Type") != "image/png" {
			t.Errorf("invalid report PNG: %v", err)
			return false
		}
		// Scheduled read: 23% left. Manual read: the fresh Codex response has 18% used.
		want := reportRed.fg.C
		if f.manual.Load() {
			want = reportGreen.fg.C
		}
		if got := color.RGBAModel.Convert(img.At(reportMargin+reportInset+10, reportCardsTop+136)); got != want {
			t.Errorf("report does not contain the expected quota bar: %v", got)
			return false
		}
		return true
	}

	telegram := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/bot111:fixture-token/sendMessage" {
			var msg struct {
				ChatID string `json:"chat_id"`
				Text   string `json:"text"`
			}
			if json.NewDecoder(r.Body).Decode(&msg) != nil || msg.ChatID != "-10042" ||
				!strings.HasPrefix(msg.Text, messageText("test")+"\n") || strings.Count(msg.Text, "\n") < 3 {
				t.Error("unexpected Telegram test alert")
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/bot111:fixture-token/sendPhoto" || !readPNG(w, r, "photo") || r.FormValue("chat_id") != "-10042" {
			t.Error("unexpected Telegram report request")
			w.WriteHeader(400)
			return
		}
		f.telegram <- r.FormValue("caption")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	cert, rawCert := telegramTestCert(t)
	telegram.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	telegram.StartTLS()
	t.Cleanup(telegram.Close)
	f.proxy = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Telegram is routed exclusively to the fixture. Never proxy to real recipients.
		if r.Method != "CONNECT" || r.Host != "api.telegram.org:443" {
			w.WriteHeader(403)
			return
		}
		target, err := net.DialTimeout("tcp", telegram.Listener.Addr().String(), 2*time.Second)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer target.Close()
		conn, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if _, err := buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || buf.Flush() != nil {
			return
		}
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		_ = target.SetDeadline(time.Now().Add(10 * time.Second))
		done := make(chan struct{})
		go func() { _, _ = io.Copy(target, buf); _ = target.Close(); close(done) }()
		_, _ = io.Copy(conn, target)
		_ = conn.Close()
		<-done
	}))
	t.Cleanup(f.proxy.Close)

	f.rocket = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-User-Id") != "fixture-user" || r.Header.Get("X-Auth-Token") != "fixture-rocket-secret" {
			t.Error("unexpected Rocket.Chat credentials")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/rooms.media/broken":
			f.failed.Add(1)
			w.WriteHeader(503)
		case "/api/v1/rooms.media/good":
			if !readPNG(w, r, "file") {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"success":true,"file":{"_id":"file-1"}}`)
		case "/api/v1/rooms.mediaConfirm/good/file-1":
			var payload struct{ Msg string }
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Msg == "" {
				t.Error("missing Rocket.Chat caption")
				w.WriteHeader(400)
				return
			}
			f.rocketChat <- payload.Msg
			fmt.Fprint(w, `{"success":true}`)
		default:
			t.Errorf("unexpected Rocket.Chat route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.rocket.Close)
	f.certs = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rawCert}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.rocket.Certificate().Raw})...)

	target, _ := url.Parse(base)
	proxy := httputil.NewSingleHostReverseProxy(target)
	direct := proxy.Director
	proxy.Director = func(r *http.Request) {
		direct(r)
		// Let the proxy transport negotiate and decode compression before ModifyResponse.
		r.Header.Del("Accept-Encoding")
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.URL.Path != "/v8/management/credentials" || response.StatusCode != 200 {
			return nil
		}
		// Keep CPA's real account labels, states and cooldowns. Simulate a provider for fresh quota reads.
		defer response.Body.Close()
		var payload struct {
			Files []map[string]any `json:"files"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			return err
		}
		for _, file := range payload.Files {
			file["quota_plugin_id"] = "fixture"
		}
		if f.manual.Load() && len(payload.Files) > 0 {
			first := payload.Files[0]
			first["quota_plugin_id"] = "plan-only"
			first["provider"] = "codex"
			first["id_token"] = map[string]string{"chatgpt_account_id": "workspace-1"}
			payload.Files = append(payload.Files, map[string]any{
				"name": "disabled.json", "disabled": true, "auth_index": "off", "quota_plugin_id": "fixture",
			})
		}
		raw, err := json.Marshal(payload)
		response.Body = io.NopCloser(bytes.NewReader(raw))
		response.ContentLength = int64(len(raw))
		response.Header.Set("Content-Length", fmt.Sprint(len(raw)))
		return err
	}
	f.management = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v8/management/plugins/plan-only/quota" {
			fmt.Fprint(w, `{"subscription":{"tierName":"Plus"},"groups":[]}`)
			return
		}
		if r.URL.Path == "/v8/management/requests/api-call" {
			var request struct {
				Index  string            `json:"auth_index"`
				Method string            `json:"method"`
				URL    string            `json:"url"`
				Header map[string]string `json:"header"`
			}
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-management" ||
				json.NewDecoder(r.Body).Decode(&request) != nil || request.Index == "" || request.Method != "GET" ||
				request.URL != "https://chatgpt.com/backend-api/wham/usage" || request.Header["Authorization"] != "Bearer $TOKEN$" ||
				request.Header["Chatgpt-Account-Id"] != "workspace-1" {
				t.Error("unexpected Codex quota request")
				w.WriteHeader(400)
				return
			}
			f.quota.Add(1)
			fmt.Fprint(w, `{"status_code":200,"body":"{\"rate_limit\":{\"primary_window\":{\"used_percent\":18,\"limit_window_seconds\":18000}}}"}`)
			return
		}
		if r.URL.Path != "/v8/management/plugins/fixture/quota" {
			proxy.ServeHTTP(w, r)
			return
		}
		var payload map[string]string
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-management" ||
			json.NewDecoder(r.Body).Decode(&payload) != nil || payload["auth_index"] == "" || payload["auth_index"] == "off" {
			t.Error("quota provider did not receive an authenticated account lookup")
			w.WriteHeader(400)
			return
		}
		f.quota.Add(1)
		fmt.Fprintf(w, `{"groups":[{"displayName":"Fixture","buckets":[{"window":"День","remainingFraction":0.23,"resetTime":%q},{"window":"Неделя","remainingFraction":0}]}]}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	t.Cleanup(f.management.Close)
	return f
}

func telegramTestCert(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"api.telegram.org"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	raw, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}, raw
}

func (f *reportFixture) configuration(paused bool) []byte {
	rocket := func(name, room string) scheduledRecipient {
		return scheduledRecipient{Name: name, Disabled: paused, Type: "rocketchat", Cron: "* * * * *", Timezone: "UTC", ServerURL: f.rocket.URL,
			RoomID: room, UserID: "fixture-user", AuthToken: "fixture-rocket-secret"}
	}
	body, _ := json.Marshal(reportSettings{Recipients: []scheduledRecipient{
		rocket("Broken room", "broken"), rocket("Healthy room", "good"),
		{Name: "Telegram report", Disabled: paused, Type: "telegram", Cron: "* * * * *", Timezone: "UTC", ChatID: "-10042", BotToken: "111:fixture-token"},
	}})
	return body
}

func (f *reportFixture) expectReports(t *testing.T) {
	t.Helper()
	telegram, rocket := f.telegram, f.rocketChat
	timeout := time.After(75 * time.Second)
	for telegram != nil || rocket != nil {
		select {
		case caption := <-telegram:
			if !strings.Contains(caption, "Аккаунтов 2") || !strings.Contains(caption, "без квот 0") {
				t.Fatalf("Telegram caption did not reflect the fresh snapshot: %s", caption)
			}
			telegram = nil
		case caption := <-rocket:
			if !strings.Contains(caption, "Аккаунтов 2") || !strings.Contains(caption, "без квот 0") {
				t.Fatalf("Rocket.Chat caption did not reflect the fresh snapshot: %s", caption)
			}
			rocket = nil
		case <-timeout:
			t.Fatalf("scheduled delivery missing (Telegram=%t, Rocket.Chat=%t, quota reads=%d, failed=%d)",
				telegram == nil, rocket == nil, f.quota.Load(), f.failed.Load())
		}
	}
	for end := time.Now().Add(5 * time.Second); f.failed.Load() == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if f.failed.Load() == 0 || f.quota.Load() != 2 {
		t.Fatalf("expected one failed channel and a shared snapshot with two quota reads, got %d and %d", f.failed.Load(), f.quota.Load())
	}
}

func checkReportSave(t *testing.T, sc int, raw []byte) {
	t.Helper()
	if sc != http.StatusOK || strings.Contains(string(raw), "fixture-rocket-secret") || strings.Contains(string(raw), "111:fixture-token") {
		t.Fatalf("scheduled report settings response invalid: status %d", sc)
	}
}
