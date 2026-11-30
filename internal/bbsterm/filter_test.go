package bbsterm

import (
	"strings"
	"testing"
)

func TestCP437Decoding(t *testing.T) {
	f := NewFilter()
	got := string(f.Write([]byte{0xC9, 0xCD, 0xBB, 0xDB}))
	if got != "╔═╗█" {
		t.Fatalf("got %q", got)
	}
}

func TestBoldBecomesBrightColor(t *testing.T) {
	f := NewFilter()
	got := string(f.Write([]byte("\x1b[1;33mX")))
	if !strings.Contains(got, "38;2;255;255;85") { // bright yellow
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "[1;") || strings.Contains(got, ";1m") {
		t.Fatalf("bold attribute leaked: %q", got)
	}
}

func TestPlainYellowIsBrown(t *testing.T) {
	f := NewFilter()
	got := string(f.Write([]byte("\x1b[33mX")))
	if !strings.Contains(got, "38;2;170;85;0") {
		t.Fatalf("got %q", got)
	}
}

func TestClearScreenHomes(t *testing.T) {
	f := NewFilter()
	got := string(f.Write([]byte("abc\x1b[2J")))
	if !strings.HasSuffix(got, "\x1b[2J\x1b[H") {
		t.Fatalf("got %q", got)
	}
}

func TestWrapAtColumn80(t *testing.T) {
	f := NewFilter()
	got := string(f.Write([]byte(strings.Repeat("x", 81))))
	want := strings.Repeat("x", 80) + "\r\nx"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEscapeSplitAcrossReads(t *testing.T) {
	f := NewFilter()
	a := string(f.Write([]byte("\x1b[1")))
	b := string(f.Write([]byte(";31mZ")))
	if a != "" || !strings.HasSuffix(b, "mZ") || !strings.Contains(b, "255;85;85") {
		t.Fatalf("got %q / %q", a, b)
	}
}

func TestTelnetStripsAndAnswers(t *testing.T) {
	var sent []byte
	tn := &telnet{w: writerFunc(func(b []byte) (int, error) { sent = append(sent, b...); return len(b), nil })}
	got := tn.filter([]byte{'h', iac, will, optEcho, 'i', iac, iac})
	if string(got) != "hi\xff" {
		t.Fatalf("got %q", got)
	}
	if string(sent) != string([]byte{iac, do, optEcho}) {
		t.Fatalf("sent %v", sent)
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(b []byte) (int, error) { return w(b) }

func TestWithDefaultPort(t *testing.T) {
	cases := map[string]string{
		"localhost":        "localhost:23",
		"example.com":      "example.com:23",
		"example.com:2002": "example.com:2002",
		"10.0.0.5":         "10.0.0.5:23",
		"::1":              "[::1]:23",
		"[::1]":            "[::1]:23",
		"[::1]:2300":       "[::1]:2300",
	}
	for in, want := range cases {
		if got := WithDefaultPort(in); got != want {
			t.Errorf("WithDefaultPort(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCursorMovesAreClamped(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\x1b[255C", "\x1b[79C"},       // "jump to right edge" idiom
		{"abc\x1b[255D", "abc\x1b[3D"},  // can't move left past column 0
		{"\x1b[79C\x1b[5C", "\x1b[79C"}, // already at edge: no-op
		{"\x1b[3;200H", "\x1b[3;80H"},   // column clamped, row kept
		{"\x1b[H", "\x1b[1;1H"},         // defaults
		{"\x1b[255Cx", "\x1b[79Cx\r\n"}, // wrap triggers at the real edge
	}
	for _, c := range cases {
		if got := string(NewFilter().Write([]byte(c.in))); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTwoByteEscapesAreSwallowed(t *testing.T) {
	if got := string(NewFilter().Write([]byte("a\x1b(Bb"))); got != "ab" {
		t.Fatalf("got %q", got)
	}
}

func TestKeyBytes(t *testing.T) {
	got := keyBytes([]byte{'a', 0x7f, iac, '\r'})
	want := []byte{'a', '\b', iac, iac, '\r'}
	if string(got) != string(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTelnetNegotiationRepliesOnce(t *testing.T) {
	var sent []byte
	tn := &telnet{w: writerFunc(func(b []byte) (int, error) { sent = append(sent, b...); return len(b), nil })}

	tn.filter([]byte{iac, do, optNAWS, iac, do, optNAWS, iac, will, optEcho, iac, will, optEcho})
	want := []byte{iac, will, optNAWS, iac, sb, optNAWS, 0, cols, 0, 25, iac, se, iac, do, optEcho}
	if string(sent) != string(want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}

	sent = nil
	tn.filter([]byte{iac, do, 99, iac, will, 99, iac, wont, optEcho})
	want = []byte{iac, wont, 99, iac, dont, 99, iac, dont, optEcho}
	if string(sent) != string(want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}
}

func TestTerminalTypeReply(t *testing.T) {
	var sent []byte
	tn := &telnet{w: writerFunc(func(b []byte) (int, error) { sent = append(sent, b...); return len(b), nil })}
	tn.filter([]byte{iac, sb, optTType, 1, iac, se})
	want := append(append([]byte{iac, sb, optTType, 0}, "ANSI"...), iac, se)
	if string(sent) != string(want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}
}
