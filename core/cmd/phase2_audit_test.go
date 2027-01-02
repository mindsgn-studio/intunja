package cmd

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

func TestTruncateStripsControlAndUsesDisplayWidth(t *testing.T) {
	got := truncate("evil\x1b[31m\nname\x07", 40)
	for _, bad := range []string{"\x1b", "\n", "\x07"} {
		if strings.Contains(got, bad) {
			t.Fatalf("truncate kept control char %q in %q", bad, got)
		}
	}
	if !strings.Contains(got, "evil") || !strings.Contains(got, "name") {
		t.Fatalf("truncate dropped visible text: %q", got)
	}

	wide := strings.Repeat("界", 30) // 60 display columns
	cut := truncate(wide, 20)
	if runewidth.StringWidth(cut) > 20 {
		t.Fatalf("wide truncate width = %d, want <= 20 (%q)", runewidth.StringWidth(cut), cut)
	}
	if !strings.HasSuffix(cut, "...") {
		t.Fatalf("wide truncate missing ellipsis: %q", cut)
	}
	if !utf8.ValidString(cut) {
		t.Fatalf("truncate split a UTF-8 rune: %q", cut)
	}
}
