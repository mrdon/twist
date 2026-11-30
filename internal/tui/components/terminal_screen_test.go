package components

import (
	"strings"
	"testing"
)

func lineText(tv *TerminalView, row int) string {
	return strings.TrimRight(strings.ReplaceAll(string(tv.lines[row]), "\x00", " "), " ")
}

func TestClearScreenHomesCursor(t *testing.T) {
	tv := NewTerminalView()
	tv.Write([]byte("old line 1\r\nold line 2\r\n"))
	tv.Write([]byte("\x1b[2Jfresh"))

	if tv.cursorY != tv.screenTop || tv.cursorX != len("fresh") {
		t.Fatalf("cursor = (%d,%d), want row %d col %d", tv.cursorX, tv.cursorY, tv.screenTop, len("fresh"))
	}
	if got := lineText(tv, tv.screenTop); got != "fresh" {
		t.Fatalf("screen row 1 = %q, want %q", got, "fresh")
	}
	if got := lineText(tv, 0); got != "old line 1" {
		t.Fatalf("scrollback row 0 = %q, want old content kept", got)
	}
}

func TestCursorPositionIgnoresUserScrollback(t *testing.T) {
	tv := NewTerminalView()
	h := tv.screenHeight()
	for i := 0; i < h*3; i++ {
		tv.Write([]byte("line\r\n"))
	}
	top := tv.screenTop

	// User scrolls back; server output must still address the live screen
	tv.scrollPage(true)
	if tv.follow {
		t.Fatalf("expected follow to stop after scrolling back")
	}
	tv.Write([]byte("\x1b[1;1HXX"))

	if got := lineText(tv, top); !strings.HasPrefix(got, "XX") {
		t.Fatalf("live screen row 1 = %q, want it to start with XX", got)
	}
	if tv.screenTop != top {
		t.Fatalf("screenTop moved from %d to %d", top, tv.screenTop)
	}
}

func TestCursorUpStopsAtScreenTop(t *testing.T) {
	tv := NewTerminalView()
	h := tv.screenHeight()
	for i := 0; i < h*2; i++ {
		tv.Write([]byte("line\r\n"))
	}
	tv.Write([]byte("\x1b[999A"))
	if tv.cursorY != tv.screenTop {
		t.Fatalf("cursorY = %d, want screenTop %d", tv.cursorY, tv.screenTop)
	}
}

func TestScrollbackIsBounded(t *testing.T) {
	tv := NewTerminalView()
	for i := 0; i < maxScrollbackLines+500; i++ {
		tv.Write([]byte("x\r\n"))
	}
	if len(tv.lines) > maxScrollbackLines {
		t.Fatalf("lines = %d, want <= %d", len(tv.lines), maxScrollbackLines)
	}
	if tv.cursorY >= len(tv.lines)+1 || tv.screenTop > tv.cursorY {
		t.Fatalf("cursor/screen out of range after trim: cursorY=%d screenTop=%d lines=%d", tv.cursorY, tv.screenTop, len(tv.lines))
	}
}
