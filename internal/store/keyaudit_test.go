package store

import (
	"context"
	"strings"
	"testing"
)

func TestTidyKeepsOnlyTextAPersonCanRead(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.7":            "203.0.113.7",
		"  curl/8.5 ":            "curl/8.5",
		"a\x1b[31mred\x07":       "a[31mred",
		"line\r\nbreak\tand tab": "linebreakand tab",
		"rtl‮override":           "rtloverride",
		"zero​width":             "zerowidth",
		"café ☕":                 "café ☕",
		"":                       "",
	} {
		if got := tidy(in, 200); got != want {
			t.Errorf("tidy(%q) = %q, want %q", in, got, want)
		}
	}
	if got := tidy(strings.Repeat("é", 300), 200); len([]rune(got)) != 200 {
		t.Errorf("cut to %d characters, want 200", len([]rune(got)))
	}
	if s := sourceOf(context.Background()); s != (Source{}) {
		t.Errorf("a context with no source has %+v", s)
	}
	if s := sourceOf(WithSource(context.Background(), "1.2.3.4\x07", "ua")); s.From != "1.2.3.4" || s.Agent != "ua" {
		t.Errorf("source %+v", s)
	}
}
