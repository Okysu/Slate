package render

import (
	"testing"

	"github.com/mattn/go-runewidth"
)

func TestPadRightEastAsianWidth(t *testing.T) {
	zh := PadRight("机器", 10)
	en := PadRight("host", 10)
	if runewidth.StringWidth(zh) != 10 {
		t.Fatalf("expected display width 10 for CJK padded string, got %d (%q)", runewidth.StringWidth(zh), zh)
	}
	if runewidth.StringWidth(en) != 10 {
		t.Fatalf("expected display width 10 for ASCII padded string, got %d (%q)", runewidth.StringWidth(en), en)
	}
}
