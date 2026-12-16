package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxSettingsBytes = 1 << 20

var errSettingsTooLarge = errors.New("settings exceed the maximum size of 1 MiB")

type quotaThresholds []int

func (q *quotaThresholds) UnmarshalJSON(raw []byte) error {
	var values []*int
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return errors.New("quota thresholds must be an array of integers")
	}
	result := make(quotaThresholds, 0, len(values))
	for _, v := range values {
		if v == nil {
			return errors.New("quota threshold must be an integer")
		}
		result = append(result, *v)
	}
	*q = result
	return nil
}

type settings struct {
	ErrorThreshold           int             `json:"errorThreshold"`
	ErrorWindowSeconds       int             `json:"errorWindowSeconds"`
	QuotaRemainingThresholds quotaThresholds `json:"quotaRemainingThresholds"`
	Webhooks                 []webhook       `json:"webhooks"`
}

type publicWebhook struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Type                  string `json:"type"`
	DestinationConfigured bool   `json:"destinationConfigured"`
}

type publicSettings struct {
	ErrorThreshold           int             `json:"errorThreshold"`
	ErrorWindowSeconds       int             `json:"errorWindowSeconds"`
	QuotaRemainingThresholds quotaThresholds `json:"quotaRemainingThresholds"`
	Webhooks                 []publicWebhook `json:"webhooks"`
}

func (s settings) public() publicSettings {
	result := publicSettings{s.ErrorThreshold, s.ErrorWindowSeconds, append([]int{}, s.QuotaRemainingThresholds...), make([]publicWebhook, 0, len(s.Webhooks))}
	for _, w := range s.Webhooks {
		result.Webhooks = append(result.Webhooks, publicWebhook{w.ID, w.Name, w.Type, true})
	}
	return result
}

func (s settings) window() time.Duration {
	return time.Duration(s.ErrorWindowSeconds) * time.Second
}

func loadSettings(path string) (settings, error) {
	s := settings{ErrorThreshold: 5, ErrorWindowSeconds: 600}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return settings{}, errors.New("cannot read Account Watcher settings")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSettingsBytes+1))
	if err != nil {
		return settings{}, errors.New("cannot read Account Watcher settings")
	}
	if err = decodeJSON(raw, &s); err != nil {
		return settings{}, errors.New("invalid saved Account Watcher settings")
	}
	if s, err = s.prepare(s); err != nil {
		return settings{}, errors.New("invalid saved Account Watcher settings")
	}
	return s, nil
}

func decodeJSON(raw []byte, target any) error {
	if len(raw) == 0 || len(raw) > maxSettingsBytes {
		return errors.New("invalid JSON body size")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return errors.New("invalid JSON body")
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid JSON body")
	}
	return nil
}

func (s settings) prepare(previous settings) (settings, error) {
	if s.ErrorThreshold < 1 || s.ErrorWindowSeconds < 1 || int64(s.ErrorWindowSeconds) > int64((1<<63-1)/time.Second) {
		return settings{}, errors.New("error threshold and window must be positive and within range")
	}
	if err := validateThresholds(s.QuotaRemainingThresholds); err != nil {
		return settings{}, errors.New("provide up to 10 distinct quota thresholds between 0 and 100")
	}
	oldByID := make(map[string]webhook, len(previous.Webhooks))
	for _, w := range previous.Webhooks {
		oldByID[w.ID] = w
	}
	ids := make(map[string]bool, len(s.Webhooks))
	for i := range s.Webhooks {
		w := &s.Webhooks[i]
		w.Name = strings.TrimSpace(w.Name)
		if w.Name == "" {
			return settings{}, fmt.Errorf("recipient %d needs a name", i+1)
		}
		if w.ID == "" {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return settings{}, errors.New("cannot create recipient identity")
			}
			w.ID = hex.EncodeToString(b[:])
		} else if old, ok := oldByID[w.ID]; ok && old.Type == w.Type {
			if w.URL == "" {
				w.URL = old.URL
			}
			if w.ChatID == "" {
				w.ChatID = old.ChatID
			}
			if w.BotToken == "" {
				w.BotToken = old.BotToken
			}
			if w.Headers == nil {
				// An edited destination must not inherit credentials for its previous URL.
				if w.URL != old.URL && len(old.Headers) > 0 {
					return settings{}, fmt.Errorf("recipient %d: specify new headers or {} after changing the URL", i+1)
				}
				w.Headers = old.Headers
			}
		}
		if ids[w.ID] {
			return settings{}, errors.New("duplicate recipient identity")
		}
		ids[w.ID] = true
		switch w.Type {
		case "telegram":
			if w.URL != "" || w.Headers != nil {
				return settings{}, fmt.Errorf("recipient %d has unexpected fields", i+1)
			}
		case "json":
			if w.ChatID != "" || w.BotToken != "" {
				return settings{}, fmt.Errorf("recipient %d has unexpected fields", i+1)
			}
		case "rocketchat":
			if w.ChatID != "" || w.BotToken != "" || w.Headers != nil {
				return settings{}, fmt.Errorf("recipient %d has unexpected fields", i+1)
			}
		default:
			return settings{}, fmt.Errorf("recipient %d has an unknown type", i+1)
		}
		if err := w.validate(); err != nil {
			return settings{}, fmt.Errorf("recipient %d: %w", i+1, err)
		}
	}
	return s, nil
}

func saveSettings(path string, s settings) error {
	return savePrivateJSON(path, s)
}

func savePrivateJSON(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(raw) >= maxSettingsBytes {
		return errSettingsTooLarge
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
