package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type webhook struct {
	ID       string            `json:"id,omitempty"`
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	URL      string            `json:"url,omitempty"`
	ChatID   string            `json:"chatId,omitempty"`
	BotToken string            `json:"botToken,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

func (w webhook) validate() error {
	if strings.TrimSpace(w.Name) == "" {
		return errors.New("укажите название получателя")
	}
	switch w.Type {
	case "telegram":
		if w.URL != "" || w.Headers != nil {
			return errors.New("для Telegram нельзя задавать URL или заголовки")
		}
		if strings.TrimSpace(w.ChatID) == "" || w.BotToken == "" ||
			strings.Trim(w.BotToken, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_:-") != "" {
			return errors.New("нужны корректные chatId и botToken")
		}
	case "json", "rocketchat":
		u, err := url.Parse(w.URL)
		if err != nil || !strings.HasPrefix(w.URL, "https://") || u.Hostname() == "" ||
			u.User != nil || strings.Contains(w.URL, "#") {
			return errors.New("нужен абсолютный HTTPS-адрес без логина и фрагмента")
		}
		for name, value := range w.Headers {
			if name == "" || strings.Trim(name, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz!#$%&'*+-.^_`|~") != "" ||
				strings.EqualFold(name, "Host") || strings.ContainsFunc(value, func(r rune) bool {
				return r < ' ' && r != '\t' || r == 0x7f
			}) {
				return errors.New("недопустимый заголовок вебхука")
			}
		}
	default:
		return errors.New("неизвестный тип получателя")
	}
	return nil
}

type alert struct {
	Type       string         `json:"type"`
	Account    string         `json:"account"`
	Text       string         `json:"text"`
	ObservedAt time.Time      `json:"observedAt"`
	Details    map[string]any `json:"details"`
}

const (
	deliveryAttempts    = 3
	deliveryTimeout     = 5 * time.Second
	deliveryRetryDelay  = 250 * time.Millisecond
	deliveryRetryCap    = 2 * time.Second
	deliveryReplyLimit  = 64 << 10
	telegramTextLimit   = 4096
	rocketChatTextLimit = 5000
)

type delivery struct {
	client *http.Client
}

func newDelivery() *delivery {
	return &delivery{client: &http.Client{
		Timeout: deliveryTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (d *delivery) send(ctx context.Context, w webhook, a alert) error {
	if err := w.validate(); err != nil {
		return err
	}
	endpoint := w.URL
	var payload any = a
	switch w.Type {
	case "telegram":
		endpoint = "https://api.telegram.org/bot" + w.BotToken + "/sendMessage"
		payload = struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}{w.ChatID, a.Text}
	case "rocketchat":
		payload = struct {
			Text string `json:"text"`
		}{a.Text}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("не удалось подготовить сообщение")
	}
	for i := 0; ; i++ {
		err, retry, delay := d.post(ctx, w, endpoint, body)
		if err == nil || !retry || i+1 == deliveryAttempts || delay > deliveryRetryCap {
			return err
		}
		timer := time.NewTimer(max(delay, deliveryRetryDelay<<i))
		select {
		case <-ctx.Done():
			timer.Stop()
			return deliveryContextError(ctx)
		case <-timer.C:
		}
	}
}

func (d *delivery) post(ctx context.Context, w webhook, endpoint string, body []byte) (err error, retry bool, delay time.Duration) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("не удалось подготовить HTTPS-запрос"), false, 0
	}
	if w.Type == "json" {
		for name, value := range w.Headers {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return deliveryTransportError(ctx, err)
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	if status == http.StatusTooManyRequests {
		delay = parseDeliveryRetryAfter(resp.Header.Get("Retry-After"))
		if w.Type == "telegram" {
			if reply, err := readDeliveryReply(resp.Body); err == nil {
				delay = max(delay, deliveryDelaySeconds(reply.Parameters.RetryAfter))
			}
		}
		return errors.New("получатель ограничил частоту запросов (HTTP 429)"), true, delay
	}
	if status < 200 || status >= 300 {
		retry := status == http.StatusRequestTimeout || status >= 500 && status <= 599 &&
			status != http.StatusNotImplemented && status != http.StatusHTTPVersionNotSupported
		return fmt.Errorf("получатель вернул HTTP %d", status), retry, parseDeliveryRetryAfter(resp.Header.Get("Retry-After"))
	}
	if w.Type == "json" {
		return nil, false, 0
	}
	reply, err := readDeliveryReply(resp.Body)
	if err != nil {
		if errors.Is(err, errDeliveryReply) {
			return err, false, 0
		}
		return deliveryTransportError(ctx, err)
	}
	if w.Type == "telegram" && !reply.OK {
		if reply.ErrorCode == http.StatusTooManyRequests {
			return errors.New("Telegram ограничил частоту запросов"), true, deliveryDelaySeconds(reply.Parameters.RetryAfter)
		}
		return errors.New("Telegram не принял сообщение"), false, 0
	}
	if w.Type == "rocketchat" && !reply.Success {
		return errors.New("Rocket.Chat не принял сообщение"), false, 0
	}
	return nil, false, 0
}

type deliveryReply struct {
	OK         bool `json:"ok"`
	Success    bool `json:"success"`
	ErrorCode  int  `json:"error_code"`
	Parameters struct {
		RetryAfter int64 `json:"retry_after"`
	} `json:"parameters"`
}

var errDeliveryReply = errors.New("некорректный ответ получателя")

func readDeliveryReply(body io.Reader) (deliveryReply, error) {
	var reply deliveryReply
	data, err := io.ReadAll(io.LimitReader(body, deliveryReplyLimit+1))
	if err != nil {
		return reply, err
	}
	if len(data) > deliveryReplyLimit || json.Unmarshal(data, &reply) != nil {
		return deliveryReply{}, errDeliveryReply
	}
	return reply, nil
}

func deliveryContextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("истекло время ожидания доставки")
	}
	return errors.New("доставка отменена")
}

func deliveryTransportError(ctx context.Context, err error) (error, bool, time.Duration) {
	if ctx.Err() != nil {
		return deliveryContextError(ctx), false, 0
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return errors.New("истекло время ожидания получателя"), true, 0
		}
		if netErr.Temporary() {
			return errors.New("получатель временно недоступен"), true, 0
		}
	}
	retry := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED)
	return errors.New("не удалось связаться с получателем по HTTPS"), retry, 0
}

func deliveryDelaySeconds(seconds int64) time.Duration {
	if seconds <= 0 {
		return 0
	}
	if seconds > int64(deliveryRetryCap/time.Second) {
		// Не повторяем запрос раньше срока, указанного получателем.
		return deliveryRetryCap + time.Second
	}
	return time.Duration(seconds) * time.Second
}

func parseDeliveryRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(header, 10, 64); err == nil {
		return deliveryDelaySeconds(seconds)
	}
	if when, err := http.ParseTime(header); err == nil {
		return max(0, time.Until(when))
	}
	if strings.Trim(header, "0123456789") == "" {
		return deliveryRetryCap + time.Second
	}
	return 0
}

func (d *delivery) test(ctx context.Context, w webhook, lines []string) (status, message string) {
	prefix := messageText("test") + "\n"
	text := strings.Join(lines, "\n")
	if strings.TrimSpace(text) == "" {
		text = messageText("empty") + "."
	}
	limit := 0
	switch w.Type {
	case "telegram":
		limit = telegramTextLimit - len([]rune(prefix))
	case "rocketchat":
		// Сервер Rocket.Chat может установить собственный лимит ниже стандартного.
		limit = rocketChatTextLimit - len([]rune(prefix))
	}
	a := alert{Type: "test", ObservedAt: time.Now().UTC()}
	sent := 0
	for text != "" {
		part, rest := splitDeliveryText(text, limit)
		a.Text = prefix + part
		if err := d.send(ctx, w, a); err != nil {
			if sent > 0 {
				return "partial", fmt.Sprintf("Принято частей: %d. %s", sent, err)
			}
			return "failed", err.Error()
		}
		sent++
		text = rest
	}
	return "accepted", "Получатель принял тестовое сообщение"
}

func splitDeliveryText(text string, limit int) (part, rest string) {
	if limit <= 0 {
		return text, ""
	}
	for i, r := range text {
		limit--
		if r > 0xffff {
			limit--
		}
		if limit < 0 {
			if nl := strings.LastIndexByte(text[:i], '\n'); nl >= 0 {
				i = nl + 1
			}
			return text[:i], text[i:]
		}
	}
	return text, ""
}
