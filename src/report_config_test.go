package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReportSettingsFileAndPublicView(t *testing.T) {
	now := time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "settings.json")
	oldData := []byte("{\"errorThreshold\":5,\"errorWindowSeconds\":600}")
	if err := os.WriteFile(oldPath, oldData, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "reports.json")
	empty, err := loadReportSettings(path)
	if err != nil || empty.Enabled || len(empty.Recipients) != 0 {
		t.Fatalf("missing report file = %+v, %v", empty, err)
	}

	input := reportSettings{Enabled: true, Recipients: []scheduledRecipient{
		{Name: " Телеграм ", Type: "telegram", Cron: " 0  9 * * 1-5 ", Timezone: "Europe/Moscow", ChatID: "-1234", BotToken: "123:telegramSecret"},
		{Name: "Rocket", Type: "rocketchat", Cron: "0 18 * * *", ServerURL: "https://rocket.example/chat/", RoomID: "room-id", UserID: "user-id", AuthToken: "rocketSecret"},
	}}
	saved, err := input.prepare(empty, now)
	if err != nil {
		t.Fatal(err)
	}
	tg, rc := saved.Recipients[0], saved.Recipients[1]
	if tg.ID == "" || rc.ID == "" || tg.ID == rc.ID || tg.Name != "Телеграм" || tg.Cron != "0 9 * * 1-5" || rc.Timezone != "UTC" {
		t.Fatal("configuration was not normalized")
	}
	if input.Recipients[0].ID != "" || input.Recipients[0].Name != " Телеграм " {
		t.Fatal("prepare mutated the input")
	}
	if err := saveReportSettings(path, saved); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
	invalid := reportSettings{Enabled: true, Recipients: []scheduledRecipient{tg, rc}}
	invalid.Recipients[1].Cron = "0 9 31 2 *"
	if _, err := invalid.prepare(saved, now); !errors.Is(err, errReportValidation) {
		t.Fatalf("invalid schedule update accepted: %v", err)
	}
	if read, err := loadReportSettings(path); err != nil || !reflect.DeepEqual(saved, read) {
		t.Fatalf("reload did not preserve settings: %v", err)
	}
	public, err := json.Marshal(saved.public(now))
	if err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"botToken", "authToken", "serverUrl", tg.BotToken, rc.AuthToken, "rocket.example"} {
		if strings.Contains(string(public), hidden) {
			t.Fatal("public settings disclosed private data")
		}
	}
	for _, visible := range []string{`"chatId":"-1234"`, `"roomId":"room-id"`, `"userId":"user-id"`, `"nextRun":"2026-12-10T09:00:00+03:00"`, `"nextRun":"2026-12-10T18:00:00Z"`} {
		if !strings.Contains(string(public), visible) {
			t.Errorf("public settings missing %s", visible)
		}
	}
	saved.Enabled = false
	public, err = json.Marshal(saved.public(now))
	if err != nil || strings.Count(string(public), `"nextRun":""`) != 2 {
		t.Fatal("disabled recipients should have no next run")
	}
	if err := saveReportSettings(path, saved); err != nil {
		t.Fatal(err)
	}
	if read, err := loadReportSettings(path); err != nil || read.Enabled {
		t.Fatalf("disabled configuration not persisted: %v", err)
	}
	if read, err := os.ReadFile(oldPath); err != nil || string(read) != string(oldData) {
		t.Fatalf("legacy settings changed: %v", err)
	}
}

func TestReportSettingsRetainSecretsOnlyForSameDestination(t *testing.T) {
	now := time.Now()
	previous, err := (reportSettings{Enabled: true, Recipients: []scheduledRecipient{
		{ID: "r", Name: "Rocket", Type: "rocketchat", Cron: "0 9 * * *", ServerURL: "https://rocket.example/chat", RoomID: "room", UserID: "user", AuthToken: "old-secret"},
	}}).prepare(reportSettings{}, now)
	if err != nil {
		t.Fatal(err)
	}
	r := previous.Recipients[0]
	r.AuthToken, r.ServerURL, r.UserID = "", "", ""
	r.Cron, r.RoomID = "10 9 * * *", "another-room"
	prepare := func(r scheduledRecipient) (reportSettings, error) {
		return (reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}}).prepare(previous, now)
	}
	if retained, err := prepare(r); err != nil || retained.Recipients[0].AuthToken != "old-secret" {
		t.Fatalf("unchanged server failed to retain credentials: %v", err)
	}

	r.ServerURL = "https://new.example"
	for _, token := range []string{"", "old-secret"} {
		r.AuthToken = token
		if _, err := prepare(r); !errors.Is(err, errReportRocketTokenStale) || !errors.Is(err, errReportValidation) {
			t.Fatal("server change accepted without a new token")
		}
	}
	r.AuthToken = "new-secret"
	if updated, err := prepare(r); err != nil || updated.Recipients[0].AuthToken != "new-secret" {
		t.Fatalf("server change rejected despite new token: %v", err)
	}
	if previous.Recipients[0].Cron != "0 9 * * *" || previous.Recipients[0].AuthToken != "old-secret" {
		t.Fatal("editing mutated the old settings")
	}
}

func TestReportSettingsUseDeliveryValidation(t *testing.T) {
	validTG := scheduledRecipient{Name: "TG", Type: "telegram", Cron: "*/15 * * * *", ChatID: "-1234", BotToken: "123:token"}
	validRC := scheduledRecipient{Name: "RC", Type: "rocketchat", Cron: "*/15 * * * *", ServerURL: "https://rocket.example", RoomID: "room", UserID: "user", AuthToken: "token"}
	longChat, longToken, longRoom, badURL, badUser := validTG, validTG, validRC, validRC, validRC
	longChat.ChatID = strings.Repeat("1", 257)
	longToken.BotToken = strings.Repeat("1", 1025)
	longRoom.RoomID = strings.Repeat("a", 257)
	badURL.ServerURL += "?secret=not-for-errors"
	badUser.UserID = "a\nb"
	for _, tt := range []struct {
		name string
		r    scheduledRecipient
	}{{"chatId", longChat}, {"botToken", longToken}, {"roomId", longRoom}, {"serverUrl", badURL}, {"userId", badUser}} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := (reportSettings{Recipients: []scheduledRecipient{tt.r}}).prepare(reportSettings{}, time.Now())
			if !errors.Is(err, errReportValidation) || strings.Contains(err.Error(), "not-for-errors") {
				t.Fatalf("got %v, want a safe validation error", err)
			}
		})
	}
}

func TestReportSettingsCronAndTimezones(t *testing.T) {
	now := time.Date(2026, 3, 7, 15, 0, 0, 0, time.UTC)
	base := scheduledRecipient{ID: "tg", Name: "TG", Type: "telegram", ChatID: "-1234", BotToken: "123:token"}
	for _, tt := range []struct {
		expr, zone, want string
	}{
		{"0 9 * * *", "America/New_York", "2026-03-08T09:00:00-04:00"},
		{"0,15,30 9-17/2 * * 1-5", "Europe/Moscow", "2026-03-09T09:00:00+03:00"},
		{"*/20 * * * *", "UTC", "2026-03-07T15:20:00Z"},
		{"61 9 * * *", "UTC", "cron"},
		{"0 0 9 * * *", "UTC", "cron"},
		{"TZ=UTC 9 * * *", "UTC", "cron"},
		{"0 9 31 2 *", "UTC", "cron"},
		{"0 9 * * *", "local/unknown", "timezone"},
		{"0 9 * * *", "Local", "timezone"},
	} {
		t.Run(tt.expr+"/"+tt.zone, func(t *testing.T) {
			r := base
			r.Cron, r.Timezone = tt.expr, tt.zone
			cfg, err := (reportSettings{Enabled: true, Recipients: []scheduledRecipient{r}}).prepare(reportSettings{}, now)
			if tt.want == "cron" || tt.want == "timezone" {
				if !errors.Is(err, errReportValidation) || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("error = %v, want validation error for %s", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			public, err := json.Marshal(cfg.public(now))
			if err != nil || !strings.Contains(string(public), `"nextRun":"`+tt.want+`"`) {
				t.Fatalf("missing nextRun %s in %s, error %v", tt.want, public, err)
			}
		})
	}
}
