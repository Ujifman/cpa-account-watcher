package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func testCardFonts(t *testing.T) reportFonts {
	t.Helper()
	label, err := newReportFace(gobold.TTF, 19)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { label.Close() })
	strong, err := newReportFace(gobold.TTF, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { strong.Close() })
	return reportFonts{label: label, strong: strong}
}

func TestRenderReportPages(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	zone := time.FixedZone("MSK", 3*60*60)
	zero := 0.0
	login := strings.Repeat("long-login-part-", 12) + "@example.test"
	paused := true
	a := reportAccount{Name: login, Provider: "codex", Plan: "Plus", State: reportAvailable, ModelsPaused: &paused}
	for i := range 27 {
		a.Windows = append(a.Windows, reportWindow{Name: fmt.Sprintf("Окно %d", i+1), Remaining: &zero, ResetsAt: at.Add(time.Hour)})
	}
	s := reportSnapshot{At: at, Accounts: []reportAccount{a, {Name: "Ёлка", State: reportUnavailable}}}
	ctx := context.Background()
	layout, stats, err := layoutReportCards(ctx, s, zone, testCardFonts(t))
	if err != nil || len(layout) < 3 || stats.available != 1 || stats.paused != 1 || stats.noQuotas != 1 {
		t.Fatalf("layout = %d pages, stats %+v, error %v", len(layout), stats, err)
	}
	var windows, empty int
	for i, page := range layout {
		for _, card := range page {
			if card.provider != "Codex" {
				empty++
				continue
			}
			if strings.Join(card.name, "") != login || len(card.name) < 2 || card.continued != (i > 0) ||
				card.plan != "Plus" || card.status != "Доступен · модели на паузе" {
				t.Fatalf("lost account header on page %d: %+v", i+1, card)
			}
			for _, row := range card.windows {
				windows++
				if strings.Join(row.label, " ") != fmt.Sprintf("Окно %d", windows) {
					t.Fatalf("missing or reordered window %d: %v", windows, row.label)
				}
			}
		}
	}
	if windows != 27 || empty != 1 {
		t.Fatalf("rendered windows = %d, no-quota cards = %d", windows, empty)
	}

	pages, err := renderReport(ctx, s, zone)
	if err != nil || len(pages) != len(layout) {
		t.Fatalf("pages = %d, err = %v", len(pages), err)
	}
	for i, page := range pages {
		wantPart := fmt.Sprintf("Часть %d/%d", i+1, len(pages))
		if !strings.Contains(page.Caption, wantPart) || !strings.Contains(page.Caption, "10.12.2026 15:30:00 +03:00") ||
			!strings.Contains(page.Caption, "доступно 1") || !strings.Contains(page.Caption, "без квот 1") ||
			strings.Contains(page.Caption, login) || utf8.RuneCountInString(page.Caption) > 1024 || len(page.PNG) > reportMaxPNG {
			t.Errorf("page %d: caption %q, PNG bytes %d", i+1, page.Caption, len(page.PNG))
		}
		img, err := png.Decode(bytes.NewReader(page.PNG))
		if err != nil {
			t.Fatalf("page %d: %v", i+1, err)
		}
		width, height := img.Bounds().Dx(), img.Bounds().Dy()
		if width != reportWidth || height > reportMaxHeight || width+height > 10_000 ||
			max(width, height) > 20*min(width, height) {
			t.Errorf("page %d: dimensions %dx%d", i+1, width, height)
		}
		if color.RGBAModel.Convert(img.At(0, 0)) != reportBlue.fg.C ||
			color.RGBAModel.Convert(img.At(reportMargin+18, reportCardsTop+18)) != reportPaper.C {
			t.Errorf("page %d: missing brand stripe or card", i+1)
		}
	}
}

func TestReportGlyphsAndWrappedText(t *testing.T) {
	const alphabet = "АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдеёжзийклмнопрстуфхцчшщъыьэюя·…%"
	for _, data := range [][]byte{goregular.TTF, gobold.TTF} {
		face, err := newReportFace(data, 20)
		if err != nil {
			t.Fatal(err)
		}
		defer face.Close()
		for _, r := range alphabet {
			if _, mask, _, _, ok := face.Glyph(fixed.Point26_6{}, r); !ok || mask == nil {
				t.Errorf("missing glyph %q", r)
			}
		}
	}
	face := testCardFonts(t).strong
	const name = "Ёмкий русский текст и длинное-имя-аккаунта"
	lines := wrapReportText(face, name, 300, 0)
	if len(lines) < 2 || strings.Join(lines, " ") != name {
		t.Fatalf("name not wrapped at a word boundary: %q", lines)
	}
	for _, line := range lines {
		if width := reportTextWidth(face, line); width > 300 {
			t.Errorf("line width %d exceeds 300: %q", width, line)
		}
	}
}

func TestReportQuotaBarsAndLocalReset(t *testing.T) {
	face := testCardFonts(t).label
	at := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	zone := time.FixedZone("MSK", 3*60*60)
	for _, tt := range []struct {
		p    float64
		want string
		tone reportTone
	}{
		{0, "0% осталось", reportRed},
		{0.0001, "<0,01% осталось", reportRed},
		{29.99, "29,99% осталось", reportRed},
		{29.999, "<30% осталось", reportRed},
		{30, "30% осталось", reportAmber},
		{69.99, "69,99% осталось", reportAmber},
		{69.999, "<70% осталось", reportAmber},
		{70, "70% осталось", reportGreen},
		{100, "100% осталось", reportGreen},
	} {
		row := layoutReportWindow(at, reportWindow{Name: "Лимит на 5 часов", Remaining: &tt.p, ResetsAt: at.Add(75 * time.Minute)}, zone, face)
		wantReset := "Сброс 11.12.2026 в 03:45 (UTC+03:00) · через 1 ч 15 мин"
		if row.value != tt.want || row.tone != tt.tone || row.reset != wantReset ||
			row.fill != int(float64(reportInner)*tt.p/100+.5) {
			t.Errorf("%v%%: %+v", tt.p, row)
		}
	}
	row := layoutReportWindow(at, reportWindow{Name: "Сутки"}, zone, face)
	if row.value != messageText("noData") || row.tone != reportGray || row.fill != 0 || row.reset != "Сброс · Нет данных" {
		t.Errorf("unknown quota: %+v", row)
	}
	if got := reportUntilReset(at, at.Add(30*time.Second)); got != "<1 мин" {
		t.Errorf("short duration = %s", got)
	}
}

func TestReportBarPixelsAndSubscription(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	zone := time.FixedZone("MSK", 3*60*60)
	s := reportSnapshot{At: at, Accounts: []reportAccount{{
		Name: "ops@example.test", Provider: "codex", Plan: "Plus", State: reportAvailable,
		ActiveUntil: time.Date(2027, 1, 3, 22, 30, 0, 0, time.UTC),
	}}}
	a := &s.Accounts[0]
	for _, p := range []float64{70, 30, 18, 0} {
		a.Windows = append(a.Windows, reportWindow{Name: "Окно", Remaining: &p})
	}
	a.Windows = append(a.Windows, reportWindow{Name: "Неизвестный остаток"})
	title, value := reportBilling(*a, zone)
	if title != "Подписка активна до" || value != "4 января 2027" {
		t.Fatalf("subscription: %s %s", title, value)
	}
	a.ActiveUntilDateOnly = true
	if _, value := reportBilling(*a, zone); value != "3 января 2027" {
		t.Errorf("date-only subscription shifted: %s", value)
	}
	if title, value := reportBilling(reportAccount{}, zone); title != "Следующая оплата" || value != messageText("noData") {
		t.Errorf("missing subscription: %s %s", title, value)
	}
	pages, err := renderReport(context.Background(), s, zone)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages = %d, err = %v", len(pages), err)
	}
	img, err := png.Decode(bytes.NewReader(pages[0].PNG))
	if err != nil {
		t.Fatal(err)
	}
	left := reportMargin + reportInset
	for i, tone := range []*reportTone{&reportGreen, &reportAmber, &reportRed, nil, nil} {
		y := reportCardsTop + 136 + i*63
		want := reportTrack.C
		if tone != nil {
			want = tone.fg.C
		}
		if got := color.RGBAModel.Convert(img.At(left+10, y)); got != want {
			t.Errorf("window %d bar start = %v, want %v", i, got, want)
		}
		if got := color.RGBAModel.Convert(img.At(left+reportInner-10, y)); got != reportTrack.C {
			t.Errorf("window %d overflowed its bar: %v", i, got)
		}
	}
}

func TestReportOverlongWindowLabelKeepsQuotaAndReset(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	p := 70.0
	s := reportSnapshot{At: at, Accounts: []reportAccount{{
		Name: "Резерв", Windows: []reportWindow{
			{Name: strings.Repeat("Широкая метка окна ", 10_000), Remaining: &p, ResetsAt: at.Add(time.Hour)},
			{Name: "Неделя"},
		},
	}}}
	ctx := context.Background()
	layout, _, err := layoutReportCards(ctx, s, time.UTC, testCardFonts(t))
	if err != nil || len(layout) != 1 || len(layout[0]) != 1 || len(layout[0][0].windows) != 2 {
		t.Fatalf("oversized label broke layout: %v", err)
	}
	row := layout[0][0].windows[0]
	if len(row.label) != reportWindowLines || !strings.HasSuffix(row.label[len(row.label)-1], "…") ||
		row.value != "70% осталось" || row.fill == 0 || !strings.Contains(row.reset, "10.12.2026 в 13:30") ||
		strings.Join(layout[0][0].windows[1].label, " ") != "Неделя" {
		t.Fatalf("oversized label changed quota data: %+v", row)
	}
	if pages, err := renderReport(ctx, s, time.UTC); err != nil || len(pages) != 1 || len(pages[0].PNG) == 0 {
		t.Fatalf("oversized label broke PNG: %d pages, %v", len(pages), err)
	}
}

func TestReportPreservesModelPauseStates(t *testing.T) {
	no, yes := false, true
	ctx := context.Background()
	s := collectReport(ctx, reportTestSource{list: []observedAccount{
		{Name: "Не наблюдался", State: reportAvailable},
		{Name: "Без пауз", State: reportAvailable, Paused: &no},
		{Name: "Модель на паузе", State: reportAvailable, Paused: &yes},
	}})
	layout, stats, err := layoutReportCards(ctx, s, time.UTC, testCardFonts(t))
	if err != nil || len(layout) != 1 || len(layout[0]) != 3 || stats.paused != 1 || stats.pauseUnknown != 1 ||
		stats.chips()[1].text != "На паузе 1 · неизвестно 1" {
		t.Fatalf("layout = %d pages, stats %+v, error %v", len(layout), stats, err)
	}
	for i, want := range []string{"Доступен · паузы неизвестны", "Доступен · пауз нет", "Доступен · модели на паузе"} {
		if got := layout[0][i].status; got != want {
			t.Errorf("account %d: pause status %q, want %q", i+1, got, want)
		}
	}
	if layout[0][2].tone != reportAmber || s.Accounts[0].ModelsPaused != nil ||
		s.Accounts[1].ModelsPaused == nil || *s.Accounts[1].ModelsPaused {
		t.Fatal("snapshot or card lost the model pause state")
	}
}

func TestReportPauseSummaryUnknownAndChipWidths(t *testing.T) {
	f := testCardFonts(t)
	s := reportSnapshot{Accounts: []reportAccount{{Name: "Первый"}, {Name: "Второй"}}}
	_, stats, err := layoutReportCards(context.Background(), s, time.UTC, f)
	if err != nil || stats.chips()[1] != (reportChip{"Паузы: нет данных", reportGray}) {
		t.Fatalf("all pause states unknown: %+v, %v", stats.chips(), err)
	}
	for _, stats := range []reportStats{
		stats,
		{total: 2, paused: 0},
		{total: 1_000_000, paused: 500_000, pauseUnknown: 500_000, noQuotas: 1_000_000},
	} {
		chips := stats.chips()
		width := (len(chips) - 1) * reportChipGap
		for _, chip := range chips {
			width += reportTextWidth(f.label, chip.text) + 2*reportPillPad
		}
		if width > reportWidth-2*reportMargin {
			t.Errorf("chips overflow the header by %d px: %+v", width-(reportWidth-2*reportMargin), chips)
		}
	}
}

func TestRenderReportCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := reportSnapshot{Accounts: []reportAccount{{Name: "Аккаунт"}}}
	if pages, err := renderReport(ctx, s, time.UTC); len(pages) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled render returned %d pages and %v", len(pages), err)
	}
	if pages, _, err := layoutReportCards(ctx, s, time.UTC, reportFonts{}); len(pages) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled layout returned %d pages and %v", len(pages), err)
	}
}

func TestRenderReportEmptyAndUnavailable(t *testing.T) {
	for _, failed := range []bool{false, true} {
		pages, err := renderReport(context.Background(), reportSnapshot{At: time.Now(), AccountsFailed: failed}, nil)
		want := "Аккаунты не найдены"
		if failed {
			want = "Не удалось получить данные"
		}
		if err != nil || len(pages) != 1 || !strings.Contains(pages[0].Caption, want) ||
			strings.Contains(pages[0].Caption, "Часть") {
			t.Fatalf("failed = %v, pages = %d, err = %v", failed, len(pages), err)
		}
	}
}
