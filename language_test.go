package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"
)

func TestNotificationLanguages(t *testing.T) {
	previous := notificationLanguage
	defer func() { notificationLanguage = previous }()
	formats := regexp.MustCompile(`%[.0-9]*[vdsf%]`)
	for i, lang := range languages {
		t.Run(lang, func(t *testing.T) {
			notificationLanguage = languageIndex(lang)
			if notificationLanguage != i {
				t.Fatal("incorrect language index")
			}
			face, err := newReportFace(reportFont(goregular.TTF), 19)
			if err != nil {
				t.Fatal(err)
			}
			defer face.Close()
			for key, row := range messages {
				text := messageText(key)
				if text == "" || strings.Join(formats.FindAllString(text, -1), "") != strings.Join(formats.FindAllString(row[0], -1), "") {
					t.Errorf("inconsistent format for %s", key)
				}
				for _, r := range text {
					if _, ok := face.GlyphAdvance(r); !ok {
						t.Errorf("%s: missing glyph %q", key, r)
					}
				}
			}
			s := reportSnapshot{At: time.Now(), Accounts: []reportAccount{{Name: "Example", State: reportAvailable}}}
			pages, err := renderReport(t.Context(), s, time.UTC)
			if err != nil || len(pages) != 1 || !strings.Contains(pages[0].Caption, (reportStats{total: 1, available: 1, noQuotas: 1}).caption()) {
				t.Fatalf("invalid localized report: %v", err)
			}
		})
	}
}
