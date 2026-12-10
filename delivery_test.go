package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

func mockDelivery(t *testing.T, handler http.HandlerFunc) (*delivery, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	d := newDelivery()
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	addr := server.Listener.Addr().String()
	transport.DialContext = func(ctx context.Context, network, requested string) (net.Conn, error) {
		if requested != addr && requested != "api.telegram.org:443" {
			return nil, errors.New("unexpected test destination")
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	d.client.Transport = transport
	t.Cleanup(d.client.CloseIdleConnections)
	return d, server.URL
}

func TestDeliveryPayloads(t *testing.T) {
	observed := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	a := alert{
		Type: "account_errors", Account: "Проект", Text: "Проект: 5 ошибок",
		ObservedAt: observed, Details: map[string]any{"count": 5},
	}
	cases := []struct {
		w          webhook
		path, host string
		want       map[string]any
		reply      string
	}{
		{
			w:    webhook{Name: "JSON", Type: "json", Headers: map[string]string{"Authorization": "Bearer mock-key"}},
			path: "/hook", want: map[string]any{
				"type": a.Type, "account": a.Account, "text": a.Text,
				"observedAt": observed.Format(time.RFC3339), "details": map[string]any{"count": float64(5)},
			},
		},
		{
			w:    webhook{Name: "Telegram", Type: "telegram", ChatID: "-100123", BotToken: "123:mock-token"},
			path: "/bot123:mock-token/sendMessage", host: "api.telegram.org",
			want: map[string]any{"chat_id": "-100123", "text": a.Text}, reply: `{"ok":true}`,
		},
		{
			w:    webhook{Name: "Rocket.Chat", Type: "rocketchat"},
			path: "/hook", want: map[string]any{"text": a.Text}, reply: `{"success":true}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.w.Type, func(t *testing.T) {
			d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.TLS == nil || r.URL.Path != tc.path ||
					r.Header.Get("Content-Type") != "application/json" || tc.host != "" && r.Host != tc.host {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != tc.w.Headers["Authorization"] {
					t.Error("unexpected authorization header")
				}
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("payload = %v, want %v", got, tc.want)
				}
				io.WriteString(w, tc.reply)
			})
			if tc.w.Type != "telegram" {
				tc.w.URL = endpoint + "/hook"
			}
			if err := d.send(context.Background(), tc.w, a); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeliveryValidate(t *testing.T) {
	for _, w := range []webhook{
		{Name: "JSON", Type: "json", URL: "http://127.0.0.1/secret"},
		{Name: "JSON", Type: "json", URL: "https://user:secret@localhost"},
		{Name: "JSON", Type: "json", URL: "https://localhost/#secret"},
		{Name: "JSON", Type: "json", URL: "https:///secret"},
		{Name: "JSON", Type: "json", URL: "https://localhost", Headers: map[string]string{"Authorization": "secret\r\n"}},
		{Name: "JSON", Type: "json", URL: "https://localhost", Headers: map[string]string{"bad header secret": "x"}},
		{Name: "Telegram", Type: "telegram", URL: "https://secret", ChatID: "1", BotToken: "123:mock"},
		{Name: "Telegram", Type: "telegram", ChatID: "1", BotToken: "123:secret/other"},
		{Name: "Telegram", Type: "telegram", BotToken: "123:secret"},
		{Name: "secret", Type: "unknown"},
	} {
		err := w.validate()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a safe validation error, got %v", err)
		}
	}
	w := webhook{Name: "Rocket.Chat", Type: "rocketchat", URL: "https://192.168.10.2:8443/hook/token"}
	if err := w.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryRetriesAreBounded(t *testing.T) {
	cases := []struct {
		name, kind, after, body string
		status, attempts        int
		succeed                 bool
	}{
		{name: "temporary then accepted", status: 503, attempts: 2, succeed: true},
		{name: "bounded 5xx", status: 502, attempts: 3},
		{name: "bounded 429", status: 429, after: "0", attempts: 3},
		{name: "429 wait exceeds budget", status: 429, after: "3600", attempts: 1},
		{name: "Telegram body wait exceeds budget", kind: "telegram", status: 429, attempts: 1, body: `{"ok":false,"parameters":{"retry_after":3600}}`},
		{name: "permanent", status: 403, attempts: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 1 && tc.succeed {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Retry-After", tc.after)
				w.WriteHeader(tc.status)
				if tc.body != "" {
					fmt.Fprint(w, tc.body)
				} else {
					fmt.Fprint(w, "raw-secret")
				}
			})
			w := webhook{Name: "JSON", Type: "json", URL: endpoint + "/path-secret?token=query-secret",
				Headers: map[string]string{"Authorization": "header-secret"}}
			if tc.kind == "telegram" {
				w = webhook{Name: "Telegram", Type: "telegram", ChatID: "123", BotToken: "123:bot-secret"}
			}
			err := d.send(context.Background(), w, alert{Text: "test"})
			if int(calls.Load()) != tc.attempts || (err == nil) != tc.succeed ||
				err != nil && strings.Contains(err.Error(), "secret") {
				t.Fatalf("attempts=%d, error=%v", calls.Load(), err)
			}
		})
	}
}

func TestDeliveryRedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Bool
	d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/followed" {
			followed.Store(true)
			return
		}
		w.Header().Set("Location", "/followed?token=leaked-secret")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	err := d.send(context.Background(), webhook{Name: "JSON", Type: "json", URL: endpoint}, alert{})
	if err == nil || followed.Load() || strings.Contains(err.Error(), "secret") {
		t.Fatalf("followed=%v, error=%v", followed.Load(), err)
	}
}

func TestDeliveryTimeoutDoesNotHoldOtherRecipient(t *testing.T) {
	started := make(chan struct{}, deliveryAttempts)
	var calls atomic.Int32
	d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/blocked" {
			io.Copy(io.Discard, r.Body)
			calls.Add(1)
			started <- struct{}{}
			<-r.Context().Done()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	d.client.Timeout = 150 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := make(chan error, 1)
	go func() {
		results <- d.send(ctx, webhook{Name: "slow", Type: "json", URL: endpoint + "/blocked?token=secret"}, alert{})
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("blocked request never started")
	}
	if err := d.send(ctx, webhook{Name: "fast", Type: "json", URL: endpoint + "/ok"}, alert{}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-results:
		t.Fatalf("slow recipient finished before the fast recipient: %v", err)
	default:
	}
	if err := <-results; err == nil || strings.Contains(err.Error(), "secret") || calls.Load() != deliveryAttempts {
		t.Fatalf("timeout attempts=%d, error=%v", calls.Load(), err)
	}
}

func TestDeliveryCancelsRetry(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		cancel()
	})
	err := d.send(ctx, webhook{Name: "JSON", Type: "json", URL: endpoint}, alert{})
	if err == nil || calls.Load() != 1 {
		t.Fatalf("attempts=%d, error=%v", calls.Load(), err)
	}
}

func TestDeliveryTestChunksAndApplicationFailure(t *testing.T) {
	for _, tc := range []struct {
		kind, status, ok, denied string
		limit, failAt            int
	}{
		{"telegram", "accepted", `{"ok":true}`, `{"ok":false,"description":"raw-secret"}`, telegramTextLimit, 0},
		{"telegram", "failed", `{"ok":true}`, `{"ok":false,"description":"raw-secret"}`, telegramTextLimit, 1},
		{"rocketchat", "partial", `{"success":true}`, `{"success":false,"error":"raw-secret"}`, rocketChatTextLimit, 2},
	} {
		t.Run(tc.kind+"/"+tc.status, func(t *testing.T) {
			const prefix = "Тест Account Watcher\n"
			lines := []string{"Первый аккаунт", strings.Repeat("😀", tc.limit), "Последний аккаунт"}
			var mu sync.Mutex
			var parts []string
			d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Text string `json:"text"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if !strings.HasPrefix(payload.Text, prefix) || len(utf16.Encode([]rune(payload.Text))) > tc.limit {
					t.Error("chunk lacks test label or exceeds channel limit")
				}
				mu.Lock()
				defer mu.Unlock()
				parts = append(parts, strings.TrimPrefix(payload.Text, prefix))
				if len(parts) == tc.failAt {
					io.WriteString(w, tc.denied)
					return
				}
				io.WriteString(w, tc.ok)
			})
			w := webhook{Name: "Rocket.Chat", Type: tc.kind, URL: endpoint}
			if tc.kind == "telegram" {
				w = webhook{Name: "Telegram", Type: tc.kind, ChatID: "1", BotToken: "123:mock"}
			}
			status, message := d.test(context.Background(), w, lines)
			if status != tc.status || strings.Contains(message, "secret") {
				t.Fatalf("test = %q, %q", status, message)
			}
			mu.Lock()
			defer mu.Unlock()
			if tc.failAt == 0 {
				if len(parts) < 2 || strings.Join(parts, "") != strings.Join(lines, "\n") {
					t.Fatal("did not preserve the complete list")
				}
			} else if len(parts) != tc.failAt {
				t.Fatalf("stopped after %d requests, want %d", len(parts), tc.failAt)
			}
		})
	}
}

func TestDeliveryTestJSONAccountRead(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  string
	}{
		{nil, "Аккаунты не найдены."},
		{[]string{"Список аккаунтов не удалось прочитать."}, "Список аккаунтов не удалось прочитать."},
	} {
		d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
			var a alert
			if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
				t.Error(err)
			}
			if a.Type != "test" || a.ObservedAt.IsZero() || a.Text != "Тест Account Watcher\n"+tc.want {
				t.Errorf("unexpected test alert: %+v", a)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		status, message := d.test(context.Background(), webhook{Name: "JSON", Type: "json", URL: endpoint}, tc.lines)
		if status != "accepted" {
			t.Fatalf("test = %q, %q", status, message)
		}
	}
}
