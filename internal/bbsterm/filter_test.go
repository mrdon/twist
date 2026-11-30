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
