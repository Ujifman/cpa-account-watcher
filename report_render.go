package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type reportPage struct {
	PNG     []byte
	Caption string
}

const (
	reportWidth       = 900
	reportMaxHeight   = 1120
	reportMargin      = 36
	reportCardsTop    = 201
	reportGap         = 12
	reportInset       = 22
	reportInner       = reportWidth - 2*(reportMargin+reportInset)
	reportWindowLines = 3
	reportMaxPNG      = 8_000_000
	reportPillPad     = 14
	reportChipGap     = 10
)

type reportTone struct{ fg, bg *image.Uniform }

func reportColor(rgb uint32) *image.Uniform {
	return image.NewUniform(color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255})
}

var (
	reportInk       = reportColor(0x171F36)
	reportSecondary = reportColor(0x47546D)
	reportBorder    = reportColor(0xDCE2ED)
	reportTrack     = reportColor(0xE9EDF5)
	reportPaper     = reportColor(0xFFFFFF)
	reportCanvas    = reportColor(0xF5F7FC)
	reportBlue      = reportTone{reportColor(0x4654C2), reportColor(0xEDF0FF)}
	reportGray      = reportTone{reportColor(0x606C83), reportColor(0xEEF1F7)}
	reportGreen     = reportTone{reportColor(0x187A5F), reportColor(0xE9F7F1)}
	reportAmber     = reportTone{reportColor(0x985200), reportColor(0xFFF4DC)}
	reportRed       = reportTone{reportColor(0xA43F4D), reportColor(0xFDEFF1)}
)

type reportFonts struct{ small, label, strong, title font.Face }

type reportCardWindow struct {
	label        []string
	value, reset string
	tone         reportTone
	fill, height int
}

type reportCard struct {
	provider, plan, status, billingTitle, billingValue string
	tone                                               reportTone
	name                                               []string
	windows                                            []reportCardWindow
	height                                             int
	continued                                          bool
}

type reportStats struct{ total, available, unavailable, unknown, paused, pauseUnknown, noQuotas int }

type reportChip struct {
	text string
	tone reportTone
}

func (s reportStats) chips() [3]reportChip {
	pause := reportChip{fmt.Sprintf(messageText("paused"), s.paused), reportAmber}
	switch {
	case s.pauseUnknown == s.total:
		pause = reportChip{messageText("pauseNA"), reportGray}
	case s.pauseUnknown > 0:
		pause.text = fmt.Sprintf(messageText("pausedUnknown"), s.paused, s.pauseUnknown)
	}
	return [3]reportChip{
		{fmt.Sprintf(messageText("accounts"), s.total), reportBlue},
		pause,
		{fmt.Sprintf(messageText("noQuota"), s.noQuotas), reportGray},
	}
}

func (s reportStats) caption() string {
	return fmt.Sprintf(messageText("summary"),
		s.total, s.available, s.unavailable, s.unknown, s.noQuotas)
}

func renderReport(ctx context.Context, s reportSnapshot, zone *time.Location) ([]reportPage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if zone == nil {
		zone = time.UTC
	}
	local := s.At.In(zone)
	stamp := local.Format("02.01.2006 15:04:05 -07:00")
	displayStamp := reportDate(local) + " · " + local.Format("15:04 (UTC-07:00)")
	var f reportFonts
	for _, spec := range []struct {
		target *font.Face
		data   []byte
		size   float64
	}{
		{&f.small, goregular.TTF, 19}, {&f.label, gobold.TTF, 19},
		{&f.strong, gobold.TTF, 24}, {&f.title, gobold.TTF, 42},
	} {
		face, err := newReportFace(reportFont(spec.data), spec.size)
		if err != nil {
			return nil, err
		}
		*spec.target = face
		defer face.Close()
	}

	var message string
	switch {
	case s.AccountsFailed:
		message = messageText("failed")
	case len(s.Accounts) == 0:
		message = messageText("empty")
	}
	caption := stamp + " · " + message
	pages := [][]reportCard{nil}
	var stats reportStats
	if message == "" {
		var err error
		pages, stats, err = layoutReportCards(ctx, s, zone, f)
		if err != nil {
			return nil, err
		}
		caption = stamp + " · " + stats.caption()
	}

	result := make([]reportPage, 0, len(pages))
	for i, cards := range pages {
		part, pageCaption := "", caption
		if len(pages) > 1 {
			part = fmt.Sprintf(messageText("part"), i+1, len(pages))
			pageCaption += " · " + part
		}
		pngBytes, err := drawReportPage(ctx, cards, message, displayStamp, part, stats, f)
		if err != nil {
			return nil, err
		}
		result = append(result, reportPage{PNG: pngBytes, Caption: pageCaption})
	}
	return result, nil
}

func newReportFace(data []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

func layoutReportCards(ctx context.Context, s reportSnapshot, zone *time.Location, f reportFonts) ([][]reportCard, reportStats, error) {
	stats := reportStats{total: len(s.Accounts)}
	const capacity = reportMaxHeight - reportCardsTop - reportMargin + reportGap
	var pages [][]reportCard
	var page []reportCard
	height := 0
	flush := func() {
		if len(page) > 0 {
			pages = append(pages, page)
			page = nil
			height = 0
		}
	}
	for _, a := range s.Accounts {
		if err := ctx.Err(); err != nil {
			return nil, stats, err
		}
		card := reportCard{provider: a.Provider, plan: a.Plan, status: messageText("unknown"), tone: reportGray}
		switch strings.ToLower(a.Provider) {
		case "codex":
			card.provider = "Codex"
		case "claude":
			card.provider = "Claude"
		}
		switch a.State {
		case reportAvailable:
			stats.available++
			card.status, card.tone = messageText("available"), reportGreen
		case reportUnavailable:
			stats.unavailable++
			card.status, card.tone = messageText("unavailable"), reportRed
		default:
			stats.unknown++
		}
		switch {
		case a.ModelsPaused == nil:
			stats.pauseUnknown++
			card.status += messageText("pauseUnknown")
		case !*a.ModelsPaused:
			card.status += messageText("noPauses")
		default:
			stats.paused++
			card.status += messageText("modelPause")
			if a.State == reportAvailable || a.State == reportUnknown {
				card.tone = reportAmber
			}
		}
		card.name = wrapReportText(f.strong, a.Name, reportInner, 0)
		card.billingTitle, card.billingValue = reportBilling(a, zone)
		base := 126 + 30*len(card.name)
		if len(a.Windows) == 0 {
			card.windows = append(card.windows, reportCardWindow{label: []string{messageText("missing")}, height: 32, tone: reportGray})
		}
		known := false
		fullHeight := base
		for _, q := range a.Windows {
			if err := ctx.Err(); err != nil {
				return nil, stats, err
			}
			known = known || q.Remaining != nil
			row := layoutReportWindow(s.At, q, zone, f.label)
			card.windows = append(card.windows, row)
			fullHeight += row.height
		}
		if !known {
			stats.noQuotas++
		}
		if len(a.Windows) == 0 {
			fullHeight += card.windows[0].height
		}
		// Короткие карточки оставляем целыми. У длинной переносим только окна.
		if fullHeight+reportGap > capacity-height {
			flush()
		}
		for len(card.windows) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, stats, err
			}
			part := card
			part.height = base
			if part.continued {
				part.height += 24
			}
			n := 0
			for n < len(card.windows) && height+part.height+card.windows[n].height+reportGap <= capacity {
				part.height += card.windows[n].height
				n++
			}
			if n == 0 {
				return nil, stats, errors.New("карточка сводки не помещается на странице")
			}
			part.windows = card.windows[:n]
			page = append(page, part)
			height += part.height + reportGap
			card.windows = card.windows[n:]
			if len(card.windows) > 0 {
				flush()
				card.continued = true
			}
		}
	}
	flush()
	return pages, stats, nil
}

func layoutReportWindow(at time.Time, q reportWindow, zone *time.Location, face font.Face) reportCardWindow {
	name := q.Name
	if name == "" {
		name = messageText("untitled")
	}
	row := reportCardWindow{value: messageText("noData"), reset: messageText("reset") + "· " + messageText("noData"), tone: reportGray}
	if q.Remaining != nil {
		p := *q.Remaining
		row.value = reportPercent(p) + messageText("left")
		row.fill = int(math.Round(reportInner * p / 100))
		switch {
		case p >= 70:
			row.tone = reportGreen
		case p >= 30:
			row.tone = reportAmber
		default:
			row.tone = reportRed
		}
	}
	if q.ResetsAt.After(at) && !q.ResetsAt.IsZero() {
		local := q.ResetsAt.In(zone)
		row.reset = messageText("reset") + local.Format(resetLayout()) + messageText("until") + reportUntilReset(at, q.ResetsAt)
	}
	row.label = wrapReportText(face, name, reportInner-reportTextWidth(face, row.value)-20, reportWindowLines)
	row.height = 63 + 24*(len(row.label)-1)
	return row
}

func reportBilling(a reportAccount, zone *time.Location) (string, string) {
	if a.ActiveUntil.IsZero() {
		return messageText("billing"), messageText("noData")
	}
	date := a.ActiveUntil
	if !a.ActiveUntilDateOnly {
		date = date.In(zone)
	}
	return messageText("active"), reportDate(date)
}

func resetLayout() string {
	if languages[notificationLanguage] == "ru" {
		return "02.01.2006 в 15:04 (UTC-07:00)"
	}
	return "2006-01-02 15:04 (UTC-07:00)"
}

func reportDate(t time.Time) string {
	if languages[notificationLanguage] != "ru" {
		return t.Format("2006-01-02")
	}
	months := [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}

func reportPercent(percent float64) string {
	switch {
	case percent == 0:
		return "0%"
	case percent < 0.01:
		return "<0,01%"
	case percent < 30 && math.Round(percent*100) == 3000:
		return "<30%"
	case percent < 70 && math.Round(percent*100) == 7000:
		return "<70%"
	case percent > 99.99 && percent < 100:
		return ">99,99%"
	default:
		n := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", percent), "0"), ".")
		return strings.ReplaceAll(n, ".", ",") + "%"
	}
}

func reportUntilReset(at, reset time.Time) string {
	if !reset.After(at) || reset.IsZero() {
		return messageText("noData")
	}
	minutes := int64(reset.Sub(at) / time.Minute)
	switch {
	case minutes == 0:
		return messageText("minute")
	case minutes < 60:
		return fmt.Sprintf(messageText("minutes"), minutes)
	case minutes < 1440:
		return fmt.Sprintf(messageText("hours"), minutes/60, minutes%60)
	default:
		return fmt.Sprintf(messageText("days"), minutes/1440, minutes/60%24)
	}
}

func reportTextWidth(face font.Face, text string) int {
	return font.MeasureString(face, text).Ceil()
}

func wrapReportText(face font.Face, text string, width, maxLines int) []string {
	text = strings.Join(strings.Fields(text), " ")
	var lines []string
	line := ""
	for _, r := range text {
		if _, ok := face.GlyphAdvance(r); !ok {
			r = '?'
		}
		for reportTextWidth(face, line+string(r)) > width && line != "" {
			if maxLines > 0 && len(lines) == maxLines-1 {
				line = strings.TrimSpace(line)
				for reportTextWidth(face, line+"…") > width && line != "" {
					_, n := utf8.DecodeLastRuneInString(line)
					line = line[:len(line)-n]
				}
				return append(lines, strings.TrimSpace(line)+"…")
			}
			if space := strings.LastIndexByte(line, ' '); space > 0 {
				lines = append(lines, line[:space])
				line = line[space+1:]
			} else {
				lines = append(lines, line)
				line = ""
			}
		}
		if r != ' ' || line != "" {
			line += string(r)
		}
	}
	return append(lines, strings.TrimSpace(line))
}

func reportBadgeLabel(face font.Face, s, fallback string, width int) string {
	if s == "" {
		s = fallback
	}
	return wrapReportText(face, s, width, 1)[0]
}

func drawReportPage(ctx context.Context, cards []reportCard, message, stamp, part string, stats reportStats, f reportFonts) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	height := reportCardsTop + reportMargin
	for _, card := range cards {
		height += card.height + reportGap
	}
	if len(cards) > 0 {
		height -= reportGap
	}
	img := image.NewRGBA(image.Rect(0, 0, reportWidth, height))
	draw.Draw(img, img.Bounds(), reportCanvas, image.Point{}, draw.Src)
	rect := func(x, y, w, h int, src *image.Uniform) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), src, image.Point{}, draw.Src)
	}
	rounded := func(x, y, w, h, r int, src *image.Uniform) {
		r = min(r, w/2, h/2)
		if r <= 0 {
			rect(x, y, w, h, src)
			return
		}
		for row := 0; row < h; row++ {
			d := max(r-1-row, row-(h-r))
			inset := 0
			if d > 0 {
				inset = r - int(math.Sqrt(float64(r*r-d*d)))
			}
			rect(x+inset, y+row, w-2*inset, 1, src)
		}
	}
	write := func(x, y int, face font.Face, text string, src *image.Uniform) {
		d := font.Drawer{Dst: img, Src: src, Face: face, Dot: fixed.P(x, y)}
		d.DrawString(text)
	}
	pill := func(x, y int, text string, tone reportTone) int {
		w := reportTextWidth(f.label, text) + 2*reportPillPad
		rounded(x, y, w, 34, 17, tone.bg)
		write(x+reportPillPad, y+23, f.label, text, tone.fg)
		return w
	}

	rect(0, 0, reportWidth, 5, reportBlue.fg)
	write(reportMargin, 43, f.label, "ACCOUNT WATCHER / CLIPROXYAPI", reportBlue.fg)
	write(reportMargin, 94, f.title, messageText("title"), reportInk)
	write(reportMargin, 130, f.small, stamp, reportSecondary)
	if part != "" {
		pill(reportWidth-reportMargin-reportTextWidth(f.label, part)-2*reportPillPad, 22, part, reportBlue)
	}
	if message != "" {
		write(reportMargin, 180, f.strong, message, reportInk)
	} else {
		x := reportMargin
		for _, chip := range stats.chips() {
			x += pill(x, 150, chip.text, chip.tone) + reportChipGap
		}
	}

	const left, right = reportMargin + reportInset, reportWidth - reportMargin - reportInset
	y := reportCardsTop
	for _, card := range cards {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rounded(reportMargin, y, reportWidth-2*reportMargin, card.height, 18, reportBorder)
		rounded(reportMargin+1, y+1, reportWidth-2*reportMargin-2, card.height-2, 17, reportPaper)
		statusX := right - reportTextWidth(f.label, card.status) - 2*reportPillPad
		pill(statusX, y+19, card.status, card.tone)
		provider := reportBadgeLabel(f.label, card.provider, messageText("provider"), 195)
		next := left + pill(left, y+19, provider, reportBlue) + 8
		plan := reportBadgeLabel(f.label, card.plan, messageText("plan"), statusX-next-36)
		pill(next, y+19, plan, reportGray)

		baseline := y + 80
		if card.continued {
			write(left, baseline-1, f.small, messageText("continued"), reportGray.fg)
			baseline += 24
		}
		for _, line := range card.name {
			write(left, baseline, f.strong, line, reportInk)
			baseline += 30
		}
		rect(left, baseline-14, reportInner, 1, reportBorder)
		rowY := baseline - 4
		for _, row := range card.windows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for i, text := range row.label {
				write(left, rowY+17+i*24, f.label, text, reportInk)
			}
			if row.value != "" {
				write(right-reportTextWidth(f.label, row.value), rowY+17, f.label, row.value, row.tone.fg)
				trackY := rowY + 26 + 24*(len(row.label)-1)
				rounded(left, trackY, reportInner, 9, 4, reportTrack)
				if row.fill > 0 {
					rounded(left, trackY, row.fill, 9, 4, row.tone.fg)
				}
				write(left, trackY+30, f.small, row.reset, reportGray.fg)
			}
			rowY += row.height
		}
		billingY := y + card.height - 48
		rounded(left, billingY, reportInner, 35, 8, reportCanvas)
		write(left+13, billingY+24, f.small, card.billingTitle, reportSecondary)
		write(right-13-reportTextWidth(f.label, card.billingValue), billingY+24, f.label, card.billingValue, reportInk)
		y += card.height + reportGap
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.Len() > reportMaxPNG {
		return nil, errors.New("PNG сводки превышает допустимый размер")
	}
	return b.Bytes(), nil
}
