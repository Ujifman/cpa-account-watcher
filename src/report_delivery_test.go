package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func testReportPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func checkReportMultipart(t *testing.T, r *http.Request, field string, page reportPage) {
	t.Helper()
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Error("invalid multipart body:", err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, header, err := r.FormFile(field)
	if err != nil {
		t.Error("image not uploaded:", err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(data, page.PNG) || header.Filename != "report.png" || header.Header.Get("Content-Type") != "image/png" {
		t.Error("wrong PNG part, filename or content type")
	}
}

func TestSendReportTelegram(t *testing.T) {
	img := testReportPNG(t, 2, 2)
	pages := []reportPage{{PNG: img, Caption: "Часть 1 из 2"}, {PNG: img, Caption: "Часть 2 из 2"}}
	var calls atomic.Int32
	d, _ := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(pages) {
			t.Error("extra request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.TLS == nil || r.Method != http.MethodPost || r.Host != "api.telegram.org" || r.URL.Path != "/bot123:mock-token/sendPhoto" {
			t.Error("wrong Telegram request")
		}
		checkReportMultipart(t, r, "photo", pages[i])
		if r.FormValue("chat_id") != "-100123" || r.FormValue("caption") != pages[i].Caption || r.FormValue("parse_mode") != "" {
			t.Error("wrong Telegram multipart fields")
		}
		io.WriteString(w, "{\"ok\":true}")
	})
	err := d.sendReport(context.Background(), scheduledRecipient{Type: "telegram", ChatID: "-100123", BotToken: "123:mock-token"}, pages)
	if err != nil || calls.Load() != 2 {
		t.Fatalf("calls=%d, error=%v", calls.Load(), err)
	}
}

func TestSendReportRocketChat(t *testing.T) {
	page := reportPage{PNG: testReportPNG(t, 2, 2), Caption: "Сводка по квотам"}
	var calls atomic.Int32
	d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Method != http.MethodPost || r.Header.Get("X-User-Id") != "mock-user" ||
			r.Header.Get("X-Auth-Token") != "mock-token" {
			t.Error("wrong HTTP method, TLS or authentication")
		}
		switch calls.Add(1) {
		case 1:
			if r.URL.Path != "/chat/api/v1/rooms.media/mock-room" {
				t.Error("wrong upload path")
			}
			checkReportMultipart(t, r, "file", page)
			io.WriteString(w, "{\"success\":true,\"file\":{\"_id\":\"mock-file\",\"url\":\"https://ignored.invalid/media\"}}")
		case 2:
			if r.URL.Path != "/chat/api/v1/rooms.mediaConfirm/mock-room/mock-file" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("wrong confirm path or content type")
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["msg"] != page.Caption {
				t.Error("confirm must contain only the caption in msg")
			}
			io.WriteString(w, "{\"success\":true,\"message\":{\"_id\":\"mock-message\"}}")
		default:
			t.Error("extra Rocket.Chat request")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	err := d.sendReport(context.Background(), scheduledRecipient{
		Type: "rocketchat", ServerURL: endpoint + "/chat/", RoomID: "mock-room", UserID: "mock-user", AuthToken: "mock-token",
	}, []reportPage{page})
	if err != nil || calls.Load() != 2 {
		t.Fatalf("calls=%d, error=%v", calls.Load(), err)
	}
}

func TestSendReportFailure(t *testing.T) {
	page := reportPage{PNG: testReportPNG(t, 2, 2), Caption: "mock-secret-caption"}
	for _, tc := range []struct {
		name, kind, body, stage string
		calls, failAt, status   int32
		unknown, drop, cancel   bool
	}{
		{name: "telegram business failure", kind: "telegram", failAt: 1, calls: 1,
			body: "{\"ok\":false,\"description\":\"mock-secret-response\"}", stage: "Telegram отклонил изображение"},
		{name: "telegram oversized reply", kind: "telegram", failAt: 1, calls: 1, unknown: true,
			body: "{\"ok\":true}" + strings.Repeat(" ", deliveryReplyLimit), stage: "Telegram sendPhoto"},
		{name: "telegram redirect", kind: "telegram", failAt: 1, calls: 1, status: 307, unknown: true, stage: "HTTP 307"},
		{name: "rocket upload denied", kind: "rocketchat", failAt: 1, calls: 1,
			body: "{\"success\":false,\"error\":\"mock-secret-response\"}", stage: "не подтвердил загрузку"},
		{name: "rocket upload missing id", kind: "rocketchat", failAt: 1, calls: 1,
			body: "{\"success\":true,\"file\":{\"url\":\"mock-secret-response\"}}", stage: "не вернул корректный ID"},
		{name: "rocket unsafe file id", kind: "rocketchat", failAt: 1, calls: 1,
			body: "{\"success\":true,\"file\":{\"_id\":\"../mock-secret-response\"}}", stage: "не вернул корректный ID"},
		{name: "rocket publish denied", kind: "rocketchat", failAt: 2, calls: 2,
			body: "{\"success\":false,\"error\":\"mock-secret-response\"}", stage: "отклонил публикацию"},
		{name: "rocket publish lost reply", kind: "rocketchat", failAt: 4, calls: 4, unknown: true, drop: true,
			stage: "принято страниц: 1 из 3, страница 2"},
		{name: "rocket cancelled during publish", kind: "rocketchat", failAt: 4, calls: 4, unknown: true, cancel: true,
			stage: "принято страниц: 1 из 3, страница 2"},
		{name: "rocket publish malformed reply", kind: "rocketchat", failAt: 2, calls: 2,
			body: "mock-secret-response", unknown: true, stage: "публикация файла Rocket.Chat"},
		{name: "rocket publish unavailable", kind: "rocketchat", failAt: 2, calls: 2,
			status: 503, unknown: true, stage: "HTTP 503"},
		{name: "rocket publish redirect", kind: "rocketchat", failAt: 2, calls: 2,
			status: 307, unknown: true, stage: "HTTP 307"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
				i := calls.Add(1)
				if i == tc.failAt {
					if tc.cancel {
						cancel()
						return
					}
					if tc.drop {
						panic(http.ErrAbortHandler)
					}
					if tc.status != 0 {
						w.Header().Set("Location", "/mock-secret-redirect")
						w.WriteHeader(int(tc.status))
					}
					io.WriteString(w, tc.body)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/api/v1/rooms.media/") {
					io.WriteString(w, "{\"success\":true,\"file\":{\"_id\":\"mock-file\"}}")
				} else {
					io.WriteString(w, "{\"ok\":true,\"success\":true}")
				}
			})
			d.client.CheckRedirect = nil
			recipient := scheduledRecipient{
				Type: tc.kind, ChatID: "mock-secret-chat", BotToken: "123:mock-secret-token",
				ServerURL: endpoint, RoomID: "mock-secret-room", UserID: "mock-secret-user", AuthToken: "mock-secret-auth",
			}
			err := d.sendReport(ctx, recipient, []reportPage{page, page, page})
			if err == nil || calls.Load() != tc.calls || errors.Is(err, errReportOutcomeUnknown) != tc.unknown ||
				!strings.Contains(err.Error(), tc.stage) || strings.Contains(err.Error(), "mock-secret") ||
				strings.Contains(err.Error(), endpoint) {
				t.Fatalf("calls=%d, error=%v", calls.Load(), err)
			}
			if d.client.CheckRedirect != nil {
				t.Error("report delivery mutated the shared client")
			}
			recipient.Type = "telegram"
			if tc.kind == "telegram" {
				recipient.Type = "rocketchat"
			}
			if err := d.sendReport(context.Background(), recipient, []reportPage{page}); err != nil {
				t.Fatalf("failure at one recipient affected the other: %v", err)
			}
		})
	}
}

func TestSendReportRejectsInvalidInput(t *testing.T) {
	page := reportPage{PNG: testReportPNG(t, 2, 2), Caption: "Сводка"}
	var calls atomic.Int32
	d, endpoint := mockDelivery(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	telegram := scheduledRecipient{Type: "telegram", ChatID: "1", BotToken: "123:mock-secret"}
	rocket := scheduledRecipient{Type: "rocketchat", ServerURL: endpoint, RoomID: "room", UserID: "user", AuthToken: "mock-secret"}
	unsafeURL, unsafeHeader := rocket, rocket
	unsafeURL.ServerURL += "?token=mock-secret"
	unsafeHeader.AuthToken += "\r\n"
	for _, tc := range []struct {
		name  string
		r     scheduledRecipient
		pages []reportPage
	}{
		{"empty report", telegram, nil},
		{"oversized PNG", telegram, []reportPage{page, {PNG: make([]byte, reportPNGLimit+1)}}},
		{"invalid PNG", telegram, []reportPage{{PNG: []byte("mock-secret")}}},
		{"telegram dimensions sum", telegram, []reportPage{{PNG: testReportPNG(t, 9999, 2)}}},
		{"telegram dimension ratio", telegram, []reportPage{{PNG: testReportPNG(t, 21, 1)}}},
		{"telegram long caption", telegram, []reportPage{{PNG: page.PNG, Caption: strings.Repeat("😀", 513)}}},
		{"rocket long caption", rocket, []reportPage{{PNG: page.PNG, Caption: strings.Repeat("а", rocketChatTextLimit+1)}}},
		{"rocket invalid URL", unsafeURL, []reportPage{page}},
		{"rocket invalid token", unsafeHeader, []reportPage{page}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.sendReport(context.Background(), tc.r, tc.pages)
			if err == nil || strings.Contains(err.Error(), "mock-secret") {
				t.Fatalf("expected safe rejection, got %v", err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("made %d requests for invalid input", calls.Load())
	}
}
