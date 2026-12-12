package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	reportPNGLimit       = 10_000_000
	telegramCaptionLimit = 1024
)

var errReportOutcomeUnknown = errors.New("результат запроса неизвестен")

func (d *delivery) sendReport(ctx context.Context, r scheduledRecipient, pages []reportPage) error {
	endpoint, captionLimit, err := reportDestination(r)
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		return errors.New("нет страниц сводки")
	}
	for i, page := range pages {
		if err := validateReportPage(page, captionLimit, r.Type == "telegram"); err != nil {
			return reportPageError(i, 0, len(pages), err)
		}
	}
	client := *d.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for i, page := range pages {
		if err := sendReportPage(ctx, &client, r, endpoint, page); err != nil {
			return reportPageError(i, i, len(pages), err)
		}
	}
	return nil
}

func reportPageError(index, sent, total int, err error) error {
	return fmt.Errorf("принято страниц: %d из %d, страница %d: %w", sent, total, index+1, err)
}

func reportDestination(r scheduledRecipient) (string, int, error) {
	switch r.Type {
	case "telegram":
		w := webhook{Name: "Сводка", Type: r.Type, ChatID: r.ChatID, BotToken: r.BotToken}
		if err := w.validate(); err != nil {
			return "", 0, err
		}
		if len(r.ChatID) > 256 || len(r.BotToken) > 1024 {
			return "", 0, errors.New("слишком длинные параметры Telegram")
		}
		return "https://api.telegram.org/bot" + r.BotToken + "/sendPhoto", telegramCaptionLimit, nil
	case "rocketchat":
		u, err := url.Parse(r.ServerURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			u.ForceQuery || u.RawQuery != "" || strings.Contains(r.ServerURL, "#") {
			return "", 0, errors.New("нужен абсолютный HTTPS-адрес Rocket.Chat без логина, запроса и фрагмента")
		}
		if !validReportPathID(r.RoomID) || !validReportHeaderValue(r.UserID) || !validReportHeaderValue(r.AuthToken) {
			return "", 0, errors.New("нужны корректные roomId, userId и authToken")
		}
		return strings.TrimRight(u.String(), "/") + "/api/v1/", rocketChatTextLimit, nil
	default:
		return "", 0, errors.New("неизвестный тип получателя сводки")
	}
}

func validReportHeaderValue(value string) bool {
	return value != "" && len(value) <= 1024 && !strings.ContainsFunc(value, func(r rune) bool {
		return r < '!' || r > '~'
	})
}

func validReportPathID(id string) bool {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_-"
	return id != "" && len(id) <= 256 && strings.Trim(id, alphabet) == ""
}

func validateReportPage(page reportPage, captionLimit int, telegram bool) error {
	if len(page.PNG) == 0 || len(page.PNG) > reportPNGLimit {
		return errors.New("пустой PNG или превышен лимит 10 МБ")
	}
	if !utf8.ValidString(page.Caption) || len(page.Caption) > utf8.UTFMax*captionLimit {
		return errors.New("некорректная или слишком длинная подпись")
	}
	if _, rest := splitDeliveryText(page.Caption, captionLimit); rest != "" {
		return errors.New("слишком длинная подпись")
	}
	size, err := png.DecodeConfig(bytes.NewReader(page.PNG))
	if err != nil {
		return errors.New("некорректный заголовок PNG")
	}
	w, h := size.Width, size.Height
	if telegram && (w > 10_000 || h > 10_000 || w+h > 10_000 || w > 20*h || h > 20*w) {
		return errors.New("размеры PNG вне лимитов Telegram")
	}
	return nil
}

func sendReportPage(ctx context.Context, client *http.Client, r scheduledRecipient, endpoint string, page reportPage) error {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fileField, uploadURL := "file", endpoint+"rooms.media/"+r.RoomID
	if r.Type == "telegram" {
		fileField, uploadURL = "photo", endpoint
		if form.WriteField("chat_id", r.ChatID) != nil || form.WriteField("caption", page.Caption) != nil {
			return errors.New("не удалось подготовить поля сводки")
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf("form-data; name=%q; filename=%q", fileField, "report.png"))
	header.Set("Content-Type", "image/png")
	part, err := form.CreatePart(header)
	if err != nil {
		return errors.New("не удалось подготовить PNG для отправки")
	}
	if _, err := part.Write(page.PNG); err != nil || form.Close() != nil {
		return errors.New("не удалось подготовить PNG для отправки")
	}
	reply, err := postReport(ctx, client, r, uploadURL, form.FormDataContentType(), body.Bytes())
	if r.Type == "telegram" {
		if err != nil {
			return fmt.Errorf("Telegram sendPhoto: %w", err)
		}
		if reply.OK == nil {
			return fmt.Errorf("Telegram sendPhoto: %w (некорректный ответ)", errReportOutcomeUnknown)
		}
		if !*reply.OK {
			return errors.New("Telegram отклонил изображение")
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("загрузка файла Rocket.Chat: %w", err)
	}
	if reply.Success == nil || !*reply.Success || !validReportPathID(reply.File.ID) {
		return errors.New("Rocket.Chat не подтвердил загрузку файла или не вернул корректный ID")
	}

	payload, err := json.Marshal(map[string]string{"msg": page.Caption})
	if err != nil {
		return errors.New("не удалось подготовить подпись Rocket.Chat")
	}
	// Повтор публикации после потери ответа может создать дубликат.
	reply, err = postReport(ctx, client, r, endpoint+"rooms.mediaConfirm/"+r.RoomID+"/"+reply.File.ID, "application/json", payload)
	if err != nil {
		return fmt.Errorf("публикация файла Rocket.Chat: %w", err)
	}
	if reply.Success == nil {
		return fmt.Errorf("публикация файла Rocket.Chat: %w (некорректный ответ)", errReportOutcomeUnknown)
	}
	if !*reply.Success {
		return errors.New("Rocket.Chat отклонил публикацию файла")
	}
	return nil
}

type reportDeliveryReply struct {
	OK      *bool `json:"ok"`
	Success *bool `json:"success"`
	File    struct {
		ID string `json:"_id"`
	} `json:"file"`
}

func postReport(ctx context.Context, client *http.Client, r scheduledRecipient, endpoint, contentType string, payload []byte) (reportDeliveryReply, error) {
	var reply reportDeliveryReply
	if ctx.Err() != nil {
		return reply, deliveryContextError(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return reply, errors.New("не удалось подготовить HTTPS-запрос")
	}
	req.Header.Set("Content-Type", contentType)
	if r.Type == "rocketchat" {
		req.Header.Set("X-User-Id", r.UserID)
		req.Header.Set("X-Auth-Token", r.AuthToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		safe, _, _ := deliveryTransportError(ctx, err)
		return reply, fmt.Errorf("%w: %s", errReportOutcomeUnknown, safe)
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	if status < 200 || status >= 300 {
		if status >= 400 && status < 500 && status != http.StatusRequestTimeout {
			return reply, fmt.Errorf("получатель отклонил запрос (HTTP %d)", status)
		}
		return reply, fmt.Errorf("%w (HTTP %d)", errReportOutcomeUnknown, status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, deliveryReplyLimit+1))
	if err != nil || len(data) > deliveryReplyLimit || json.Unmarshal(data, &reply) != nil {
		return reportDeliveryReply{}, fmt.Errorf("%w: %s", errReportOutcomeUnknown, errDeliveryReply)
	}
	return reply, nil
}
