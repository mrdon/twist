// Package bbsterm is a minimal ANSI-BBS telnet client that runs in your normal
// terminal and keeps its native buffer and scrollback.
//
// Instead of emulating a screen, it rewrites the DOS-style output on the fly
// into something a modern xterm-like terminal renders correctly:
//   - CP437 bytes -> UTF-8 (box drawing, blocks, etc.)
//   - colors -> explicit 24-bit VGA palette, bold -> bright (no bold font)
//   - ESC[2J also homes the cursor, like ANSI.SYS
//   - DOS-style immediate wrap at column 80
package bbsterm

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
	"golang.org/x/text/encoding/charmap"
)

const cols = 80

// Standard VGA text-mode palette, indexed by VGA color number.
var vga = [16][3]int{
	{0x00, 0x00, 0x00}, {0x00, 0x00, 0xAA}, {0x00, 0xAA, 0x00}, {0x00, 0xAA, 0xAA},
	{0xAA, 0x00, 0x00}, {0xAA, 0x00, 0xAA}, {0xAA, 0x55, 0x00}, {0xAA, 0xAA, 0xAA},
	{0x55, 0x55, 0x55}, {0x55, 0x55, 0xFF}, {0x55, 0xFF, 0x55}, {0x55, 0xFF, 0xFF},
	{0xFF, 0x55, 0x55}, {0xFF, 0x55, 0xFF}, {0xFF, 0xFF, 0x55}, {0xFF, 0xFF, 0xFF},
}

// ANSI color index (30-37 order) -> VGA color number.
var ansiToVGA = [8]int{0, 4, 2, 6, 1, 5, 3, 7}

type attrs struct {
	fg, bg           int // ANSI indexes 0-7
	bold, blink, rev bool
}

var defaultAttrs = attrs{fg: 7, bg: 0}

// Filter converts a DOS ANSI-BBS byte stream into xterm-friendly UTF-8.
type Filter struct {
	state  int // 0 normal, 1 ESC, 2 CSI
	csi    []byte
	col    int
	saved  int
	cur    attrs
	decode [256]string
}

func NewFilter() *Filter {
	f := &Filter{cur: defaultAttrs}
	for i := 0; i < 256; i++ {
		f.decode[i] = string(charmap.CodePage437.DecodeByte(byte(i)))
	}
	return f
}

// Init returns the escape sequence that sets the starting colors.
func (f *Filter) Init() []byte { return []byte(f.sgrString()) }

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

func (f *Filter) Write(in []byte) []byte {
	var out bytes.Buffer
	for _, b := range in {
		switch f.state {
		case 0:
			switch {
			case b == 0x1b:
				f.state = 1
			case b == '\r':
				f.col = 0
				out.WriteByte(b)
			case b == '\n', b == 0x07:
				out.WriteByte(b)
			case b == '\b':
				f.col = max(0, f.col-1)
				out.WriteByte(b)
			case b == '\t':
				f.col = min((f.col/8+1)*8, cols-1)
				out.WriteByte(b)
			case b == 0x0c:
				f.col = 0
				out.WriteString("\x1b[2J\x1b[H")
			case b < 0x20 || b == 0x7f:
				// other control codes aren't printed
			default:
				out.WriteString(f.decode[b])
				f.col++
				if f.col >= cols { // ANSI.SYS wraps immediately
					f.col = 0
					out.WriteString("\r\n")
				}
			}
		case 1:
			switch b {
			case '[':
				f.state = 2
				f.csi = f.csi[:0]
			case '7':
				f.saved = f.col
				out.WriteString("\x1b7")
				f.state = 0
			case '8':
				f.col = f.saved
				out.WriteString("\x1b8")
				f.state = 0
			default:
				f.state = 0
			}
		case 2:
			if b >= 0x40 && b <= 0x7e {
				f.csi_(&out, b, string(f.csi))
				f.state = 0
			} else if len(f.csi) < 64 {
				f.csi = append(f.csi, b)
			}
		}
	}
	return out.Bytes()
}

func parseParams(p string) []int {
	p = strings.TrimLeft(p, "?=<>")
	if p == "" {
		return nil
	}
	parts := strings.Split(p, ";")
	out := make([]int, len(parts))
	for i, v := range parts {
		out[i], _ = strconv.Atoi(v)
	}
	return out
}

func arg(ps []int, i, def int) int {
	if i < len(ps) && ps[i] > 0 {
		return ps[i]
	}
	return def
}

func (f *Filter) csi_(out *bytes.Buffer, cmd byte, raw string) {
	ps := parseParams(raw)
	switch cmd {
	case 'm':
		f.sgr(ps)
		out.WriteString(f.sgrString())
		return
	case 'H', 'f':
		f.col = clamp(arg(ps, 1, 1)-1, 0, cols-1)
	case 'C':
		f.col = clamp(f.col+arg(ps, 0, 1), 0, cols-1)
	case 'D':
		f.col = clamp(f.col-arg(ps, 0, 1), 0, cols-1)
	case 'J':
		if arg(ps, 0, 0) == 2 { // ANSI.SYS also homes the cursor
			f.col = 0
			out.WriteString("\x1b[2J\x1b[H")
			return
		}
	case 's':
		f.saved = f.col
	case 'u':
		f.col = f.saved
	case 'A', 'B', 'K', 'n':
		// pass through unchanged
	default:
		return // drop anything else (modes, etc.)
	}
	out.WriteString("\x1b[" + raw + string(cmd))
}

func (f *Filter) sgr(ps []int) {
	if len(ps) == 0 {
		ps = []int{0}
	}
	for _, p := range ps {
		switch {
		case p == 0:
			f.cur = defaultAttrs
		case p == 1:
			f.cur.bold = true
		case p == 22:
			f.cur.bold = false
		case p == 5 || p == 6:
			f.cur.blink = true
		case p == 25:
			f.cur.blink = false
		case p == 7:
			f.cur.rev = true
		case p == 27:
			f.cur.rev = false
		case p >= 30 && p <= 37:
			f.cur.fg = p - 30
		case p == 39:
			f.cur.fg = defaultAttrs.fg
		case p >= 40 && p <= 47:
			f.cur.bg = p - 40
		case p == 49:
			f.cur.bg = defaultAttrs.bg
		case p >= 90 && p <= 97:
			f.cur.fg, f.cur.bold = p-90, true
		}
	}
}

func (f *Filter) sgrString() string {
	fg := ansiToVGA[f.cur.fg]
	if f.cur.bold {
		fg += 8
	}
	bg := ansiToVGA[f.cur.bg]
	if f.cur.rev {
		fg, bg = bg, fg
	}
	s := "\x1b[0"
	if f.cur.blink {
		s += ";5"
	}
	c, d := vga[fg], vga[bg]
	return s + fmt.Sprintf(";38;2;%d;%d;%d;48;2;%d;%d;%dm", c[0], c[1], c[2], d[0], d[1], d[2])
}

// --- telnet ---

const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	se   = 240

	optBinary = 0
	optEcho   = 1
	optSGA    = 3
	optTType  = 24
	optNAWS   = 31
)

type telnet struct {
	w     io.Writer
	state int // 0 data, 1 IAC, 2 option verb, 3 SB, 4 SB+IAC
	verb  byte
	sbBuf []byte
}

func (t *telnet) send(b ...byte) { t.w.Write(b) }

// filter strips telnet commands from in and answers negotiations.
func (t *telnet) filter(in []byte) []byte {
	var out []byte
	for _, b := range in {
		switch t.state {
		case 0:
			if b == iac {
				t.state = 1
			} else {
				out = append(out, b)
			}
		case 1:
			switch b {
			case iac:
				out = append(out, iac)
				t.state = 0
			case do, dont, will, wont:
				t.verb, t.state = b, 2
			case sb:
				t.sbBuf, t.state = t.sbBuf[:0], 3
			default:
				t.state = 0
			}
		case 2:
			t.negotiate(t.verb, b)
			t.state = 0
		case 3:
			if b == iac {
				t.state = 4
			} else {
				t.sbBuf = append(t.sbBuf, b)
			}
		case 4:
			if b == se {
				t.subneg(t.sbBuf)
				t.state = 0
			} else {
				t.sbBuf = append(t.sbBuf, b)
				t.state = 3
			}
		}
	}
	return out
}

func (t *telnet) negotiate(verb, opt byte) {
	switch verb {
	case will:
		switch opt {
		case optEcho, optSGA, optBinary:
			t.send(iac, do, opt)
		default:
			t.send(iac, dont, opt)
		}
	case do:
		switch opt {
		case optBinary, optSGA, optTType:
			t.send(iac, will, opt)
		case optNAWS:
			t.send(iac, will, opt)
			t.send(iac, sb, optNAWS, 0, cols, 0, 25, iac, se)
		default:
			t.send(iac, wont, opt)
		}
	}
}

func (t *telnet) subneg(buf []byte) {
	if len(buf) >= 2 && buf[0] == optTType && buf[1] == 1 { // SEND
		msg := append([]byte{iac, sb, optTType, 0}, "ANSI"...)
		t.w.Write(append(msg, iac, se))
	}
}

// keyBytes maps local keyboard input to what a DOS-era server expects.
func keyBytes(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for _, b := range in {
		switch b {
		case 0x7f:
			out = append(out, '\b') // Backspace
		case iac:
			out = append(out, iac, iac)
		default:
			out = append(out, b)
		}
	}
	return out
}

// DefaultPort is used when an address has no port.
const DefaultPort = "23"

// WithDefaultPort adds DefaultPort to addr if it doesn't specify a port.
// Accepts "host", "host:port", "1.2.3.4", "::1", and "[::1]:port".
func WithDefaultPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), DefaultPort)
}

// Run connects to addr and relays between it and the current terminal until
// the connection closes or the user presses Ctrl-].
func Run(addr string) error {
	addr = WithDefaultPort(addr)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()

	if term.IsTerminal(int(os.Stdin.Fd())) {
		old, err := term.MakeRaw(int(os.Stdin.Fd()))
		if err != nil {
			return fmt.Errorf("raw mode: %w", err)
		}
		defer term.Restore(int(os.Stdin.Fd()), old)
	}
	os.Stdout.WriteString("Connected to " + addr + ". Press Ctrl-] to quit.\r\n")

	f := NewFilter()
	tn := &telnet{w: conn}
	os.Stdout.Write(f.Init())

	done := make(chan string, 2)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				os.Stdout.Write(f.Write(tn.filter(buf[:n])))
			}
			if err != nil {
				done <- "connection closed"
				return
			}
		}
	}()
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				done <- ""
				return
			}
			in := buf[:n]
			if i := bytes.IndexByte(in, 0x1d); i >= 0 { // Ctrl-]
				conn.Write(keyBytes(in[:i]))
				done <- ""
				return
			}
			conn.Write(keyBytes(in))
		}
	}()

	msg := <-done
	os.Stdout.WriteString("\x1b[0m\r\n")
	if msg != "" {
		os.Stdout.WriteString(msg + "\r\n")
	}
	return nil
}
