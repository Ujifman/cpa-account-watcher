package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var (
	errReportValidation       = errors.New("некорректные настройки сводок")
	errReportRocketTokenStale = fmt.Errorf("%w: после смены serverUrl или userId укажите новый authToken", errReportValidation)
)

type scheduledRecipient struct {
	ID        string `json:"id"`
	Disabled  bool   `json:"disabled,omitempty"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Cron      string `json:"cron"`
	Timezone  string `json:"timezone"`
	ChatID    string `json:"chatId,omitempty"`
	BotToken  string `json:"botToken,omitempty"`
	ServerURL string `json:"serverUrl,omitempty"`
	RoomID    string `json:"roomId,omitempty"`
	UserID    string `json:"userId,omitempty"`
	AuthToken string `json:"authToken,omitempty"`
}

type reportSettings struct {
	Recipients []scheduledRecipient `json:"recipients"`
}

// Older files and clients include a global flag. Only per-chat pauses apply.
type reportSettingsInput struct {
	reportSettings
	LegacyEnabled bool `json:"enabled"`
}

func loadReportSettings(path string) (reportSettings, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return reportSettings{}, nil
	}
	if err != nil {
		return reportSettings{}, errors.New("не удалось прочитать настройки сводок")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSettingsBytes+1))
	if err != nil {
		return reportSettings{}, errors.New("не удалось прочитать настройки сводок")
	}
	var saved *reportSettingsInput
	if err := decodeJSON(raw, &saved); err != nil || saved == nil {
		return reportSettings{}, errors.New("некорректный файл настроек сводок")
	}
	return saved.prepare(reportSettings{}, time.Now())
}

func (s reportSettings) prepare(previous reportSettings, now time.Time) (reportSettings, error) {
	s.Recipients = slices.Clone(s.Recipients)
	oldByID := make(map[string]scheduledRecipient, len(previous.Recipients))
	for _, r := range previous.Recipients {
		oldByID[r.ID] = r
	}
	ids := make(map[string]bool, len(s.Recipients))
	for i := range s.Recipients {
		r := &s.Recipients[i]
		old := oldByID[r.ID]
		if err := r.prepare(old, now); err != nil {
			return reportSettings{}, fmt.Errorf("получатель %d: %w", i+1, err)
		}
		if r.ID == "" {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return reportSettings{}, errors.New("не удалось создать идентификатор получателя")
			}
			r.ID = hex.EncodeToString(b[:])
		}
		if ids[r.ID] {
			return reportSettings{}, fmt.Errorf("%w: у получателя %d повторяется id", errReportValidation, i+1)
		}
		ids[r.ID] = true
	}
	return s, nil
}

func (r *scheduledRecipient) prepare(old scheduledRecipient, now time.Time) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return fmt.Errorf("%w: укажите name", errReportValidation)
	}
	r.Cron = strings.Join(strings.Fields(r.Cron), " ")
	r.Timezone = strings.TrimSpace(r.Timezone)
	if r.Timezone == "" {
		r.Timezone = "UTC"
	}
	schedule, err := parseReportSchedule(*r)
	if err != nil {
		return err
	}
	if schedule.Next(now.In(schedule.Location)).IsZero() {
		return fmt.Errorf("%w: cron не даёт следующего запуска", errReportValidation)
	}

	switch r.Type {
	case "telegram":
		if r.ServerURL != "" || r.RoomID != "" || r.UserID != "" || r.AuthToken != "" {
			return fmt.Errorf("%w: для Telegram допустимы только chatId и botToken", errReportValidation)
		}
		r.ChatID = strings.TrimSpace(r.ChatID)
		if old.Type == r.Type {
			if r.ChatID == "" {
				r.ChatID = old.ChatID
			}
			if r.BotToken == "" {
				r.BotToken = old.BotToken
			}
		}
	case "rocketchat":
		if r.ChatID != "" || r.BotToken != "" {
			return fmt.Errorf("%w: chatId и botToken допустимы только для Telegram", errReportValidation)
		}
		if err := r.prepareRocket(old); err != nil {
			return err
		}
	}
	if _, _, err := reportDestination(*r); err != nil {
		return fmt.Errorf("%w: %w", errReportValidation, err)
	}
	return nil
}

func (r *scheduledRecipient) prepareRocket(old scheduledRecipient) error {
	r.ServerURL = strings.TrimSpace(r.ServerURL)
	r.RoomID = strings.TrimSpace(r.RoomID)
	r.UserID = strings.TrimSpace(r.UserID)
	if old.Type == r.Type {
		if r.ServerURL == "" {
			r.ServerURL = old.ServerURL
		}
		if r.RoomID == "" {
			r.RoomID = old.RoomID
		}
		if r.UserID == "" {
			r.UserID = old.UserID
		}
	}
	r.ServerURL = strings.TrimRight(r.ServerURL, "/")
	if old.Type == r.Type {
		if (r.ServerURL != old.ServerURL || r.UserID != old.UserID) &&
			(r.AuthToken == "" || r.AuthToken == old.AuthToken) {
			return errReportRocketTokenStale
		}
		if r.AuthToken == "" {
			r.AuthToken = old.AuthToken
		}
	}
	return nil
}

func saveReportSettings(path string, s reportSettings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(raw) >= maxSettingsBytes {
		return errSettingsTooLarge
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "reports-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type publicScheduledRecipient struct {
	ID       string `json:"id"`
	Disabled bool   `json:"disabled"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Cron     string `json:"cron"`
	Timezone string `json:"timezone"`
	NextRun  string `json:"nextRun"`
	ChatID   string `json:"chatId,omitempty"`
	RoomID   string `json:"roomId,omitempty"`
	UserID   string `json:"userId,omitempty"`
}

func (s reportSettings) public(now time.Time) any {
	result := struct {
		Recipients []publicScheduledRecipient `json:"recipients"`
	}{make([]publicScheduledRecipient, 0, len(s.Recipients))}
	for _, r := range s.Recipients {
		p := publicScheduledRecipient{
			ID: r.ID, Disabled: r.Disabled, Name: r.Name, Type: r.Type, Cron: r.Cron, Timezone: r.Timezone,
			ChatID: r.ChatID, RoomID: r.RoomID, UserID: r.UserID,
		}
		if !r.Disabled {
			if schedule, err := parseReportSchedule(r); err == nil {
				if next := schedule.Next(now.In(schedule.Location)); !next.IsZero() {
					p.NextRun = next.Format(time.RFC3339)
				}
			}
		}
		result.Recipients = append(result.Recipients, p)
	}
	return result
}
