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
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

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
	fg, bg                    int // ANSI indexes 0-7
	bold, blink, rev, conceal bool
}

var defaultAttrs = attrs{fg: 7, bg: 0}

// Filter converts a DOS ANSI-BBS byte stream into xterm-friendly UTF-8.
type Filter struct {
	state  filterState
	csi    []byte
	col    int
	saved  int
	cur    attrs
	decode [256]string
}

type filterState int

const (
	stText    filterState = iota
	stEsc                 // after ESC
	stEscSkip             // after ESC + intermediate (e.g. "ESC ("): skip one byte
	stCSI                 // after ESC [
)

func NewFilter() *Filter {
	f := &Filter{cur: defaultAttrs}
	for i := 0; i < 256; i++ {
		f.decode[i] = string(charmap.CodePage437.DecodeByte(byte(i)))
	}
	return f
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

func (f *Filter) Write(in []byte) []byte {
	var out bytes.Buffer
	for _, b := range in {
		switch f.state {
		case stText:
			f.text(&out, b)
		case stEsc:
			f.state = stText
			switch {
			case b == '[':
				f.state = stCSI
				f.csi = f.csi[:0]
			case b == 0x1b:
				f.state = stEsc
			case b == '7':
				f.saved = f.col
				out.WriteString("\x1b7" + f.sgrString())
			case b == '8':
				f.col = f.saved
				out.WriteString("\x1b8" + f.sgrString())
			case b >= 0x20 && b <= 0x2f:
				f.state = stEscSkip
			}
		case stEscSkip:
			f.state = stText
		case stCSI:
			switch {
			case b >= 0x40 && b <= 0x7e:
				f.state = stText
				f.handleCSI(&out, b, string(f.csi))
			case b == 0x1b: // a new escape interrupts this one
				f.state = stEsc
			case b == 0x18 || b == 0x1a: // CAN/SUB abort the sequence
				f.state = stText
			case b < 0x20: // other controls take effect mid-sequence
				f.text(&out, b)
			case len(f.csi) < 64:
				f.csi = append(f.csi, b)
			}
		}
	}
	return out.Bytes()
}

// text handles a byte outside any escape sequence.
func (f *Filter) text(out *bytes.Buffer, b byte) {
	switch {
	case b == 0x1b:
		f.state = stEsc
	case b == '\r':
		f.col = 0
		out.WriteByte(b)
	case b == '\n', b == 0x07:
		out.WriteByte(b)
	case b == '\b':
		if f.col > 0 {
			f.col--
			out.WriteByte(b)
		}
	case b == '\t':
		// Emit an explicit move: a real tab can go past column 80 on a
		// wide terminal.
		f.moveCol(out, min((f.col/8+1)*8, cols-1))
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
}

// moveCol moves the cursor horizontally to column to.
func (f *Filter) moveCol(out *bytes.Buffer, to int) {
	if d := to - f.col; d > 0 {
		fmt.Fprintf(out, "\x1b[%dC", d)
	} else if d < 0 {
		fmt.Fprintf(out, "\x1b[%dD", -d)
	}
	f.col = to
}

func parseParams(p string) []int {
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

func (f *Filter) handleCSI(out *bytes.Buffer, cmd byte, raw string) {
	if strings.ContainsAny(raw, "?=<>") {
		return // private/mode sequences mean nothing to ANSI.SYS
	}
	ps := parseParams(raw)
	switch cmd {
	case 'm':
		f.sgr(ps)
		out.WriteString(f.sgrString())
	// Cursor moves are re-emitted with clamped values: BBS output often uses
	// ESC[255C to mean "right edge", which would overshoot a wide terminal.
	case 'H', 'f':
		f.col = clamp(arg(ps, 1, 1)-1, 0, cols-1)
		fmt.Fprintf(out, "\x1b[%d;%dH", arg(ps, 0, 1), f.col+1)
	case 'C':
		f.moveCol(out, clamp(f.col+arg(ps, 0, 1), 0, cols-1))
	case 'D':
		f.moveCol(out, clamp(f.col-arg(ps, 0, 1), 0, cols-1))
	case 'J':
		if arg(ps, 0, 0) == 2 { // ANSI.SYS also homes the cursor
			f.col = 0
			out.WriteString("\x1b[2J\x1b[H")
		} else {
			out.WriteString("\x1b[" + raw + "J")
		}
	// ANSI.SYS saves only the position, but xterm-style terminals also
	// restore colors, so reassert the current colors after restoring.
	case 's':
		f.saved = f.col
		out.WriteString("\x1b[s")
	case 'u':
		f.col = f.saved
		out.WriteString("\x1b[u" + f.sgrString())
	case 'A', 'B', 'K', 'n':
		out.WriteString("\x1b[" + raw + string(cmd))
	}
	// anything else is dropped
}

func (f *Filter) sgr(ps []int) {
	if len(ps) == 0 {
		ps = []int{0}
	}
	for i := 0; i < len(ps); i++ {
		switch p := ps[i]; {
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
		case p == 8:
			f.cur.conceal = true
		case p == 28:
			f.cur.conceal = false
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
		case p == 38 || p == 48:
			// Extended color (not ANSI.SYS): skip its arguments.
			if i+1 < len(ps) && ps[i+1] == 5 {
				i += 2
			} else if i+1 < len(ps) && ps[i+1] == 2 {
				i += 4
			}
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
	if f.cur.conceal {
		fg = bg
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
	him   [256]bool // options the server has enabled
	us    [256]bool // options we have enabled

	// binary mirrors us[optBinary] for the keyboard goroutine.
	binary atomic.Bool
}

const maxSB = 256 // longest subnegotiation we'll buffer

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
			} else if len(t.sbBuf) < maxSB {
				t.sbBuf = append(t.sbBuf, b)
			}
		case 4:
			if b == se {
				t.subneg(t.sbBuf)
				t.state = 0
			} else {
				if len(t.sbBuf) < maxSB {
					t.sbBuf = append(t.sbBuf, b)
				}
				t.state = 3
			}
		}
	}
	return out
}

// negotiate answers option requests, replying only when an option's state
// changes so a server that repeats itself can't start a negotiation loop.
func (t *telnet) negotiate(verb, opt byte) {
	switch verb {
	case will:
		switch {
		case opt != optEcho && opt != optSGA && opt != optBinary:
			t.send(iac, dont, opt)
		case !t.him[opt]:
			t.him[opt] = true
			t.send(iac, do, opt)
		}
	case wont:
		if t.him[opt] {
			t.him[opt] = false
			t.send(iac, dont, opt)
		}
	case do:
		switch {
		case opt != optBinary && opt != optSGA && opt != optTType && opt != optNAWS:
			t.send(iac, wont, opt)
		case !t.us[opt]:
			t.us[opt] = true
			t.binary.Store(t.us[optBinary])
			t.send(iac, will, opt)
			if opt == optNAWS {
				t.send(iac, sb, optNAWS, 0, cols, 0, 25, iac, se)
			}
		}
	case dont:
		if t.us[opt] {
			t.us[opt] = false
			t.binary.Store(t.us[optBinary])
			t.send(iac, wont, opt)
		}
	}
}

func (t *telnet) subneg(buf []byte) {
	if len(buf) >= 2 && buf[0] == optTType && buf[1] == 1 { // SEND
		t.send(append(append([]byte{iac, sb, optTType, 0}, "ANSI"...), iac, se)...)
	}
}

// keyBytes maps local keyboard input to what a DOS-era server expects.
// Outside binary mode, telnet requires a bare CR to be sent as CR NUL.
func keyBytes(in []byte, binary bool) []byte {
	out := make([]byte, 0, len(in))
	for _, b := range in {
		switch {
		case b == 0x7f:
			out = append(out, '\b') // Backspace
		case b == iac:
			out = append(out, iac, iac)
		case b == '\r' && !binary:
			out = append(out, '\r', 0)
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
	if host, port, err := net.SplitHostPort(addr); err == nil {
		if port == "" { // "host:"
			return net.JoinHostPort(host, DefaultPort)
		}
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
	os.Stdout.WriteString(f.sgrString())

	// Every exit path goes through done so Run returns and the deferred
	// terminal restore runs. A nil error with a message is a clean exit.
	type result struct {
		msg string
		err error
	}
	done := make(chan result, 4)
	guard := func() {
		if r := recover(); r != nil {
			done <- result{err: fmt.Errorf("internal error: %v", r)}
		}
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer signal.Stop(sigs)
	go func() {
		if s, ok := <-sigs; ok {
			done <- result{err: fmt.Errorf("interrupted by %s", s)}
		}
	}()

	go func() {
		defer guard()
		buf := make([]byte, 4096)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				os.Stdout.Write(f.Write(tn.filter(buf[:n])))
			}
			if errors.Is(err, io.EOF) {
				done <- result{msg: "connection closed"}
				return
			} else if err != nil {
				done <- result{err: fmt.Errorf("read: %w", err)}
				return
			}
		}
	}()
	// The stdin reader may stay blocked after Run returns; it dies with the
	// process, which is fine because Run is only called once.
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	go func() {
		defer guard()
		buf := make([]byte, 256)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				if interactive {
					done <- result{}
				}
				// Piped input ran out: keep showing output until the
				// server closes.
				return
			}
			in, quit := buf[:n], false
			if i := bytes.IndexByte(in, 0x1d); i >= 0 { // Ctrl-]
				in, quit = in[:i], true
			}
			if _, err := conn.Write(keyBytes(in, tn.binary.Load())); err != nil {
				done <- result{err: fmt.Errorf("write: %w", err)}
				return
			}
			if quit {
				done <- result{}
				return
			}
		}
	}()

	res := <-done
	os.Stdout.WriteString("\x1b[0m\r\n")
	if res.msg != "" {
		os.Stdout.WriteString(res.msg + "\r\n")
	}
	return res.err
}
