package components

import (
	"math"
	"strings"
	"sync"
	"twist/internal/ansi"
	"twist/internal/theme"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TerminalView is a terminal component optimized for terminal emulation with ANSI support
type TerminalView struct {
	*tview.Box

	// Terminal-specific storage - 2D grid for efficient cursor operations
	lines  [][]rune        // Screen lines as runes
	colors [][]tcell.Style // Per-character colors and attributes
	width  int             // Current terminal width
	height int             // Current terminal height

	// Cursor state
	cursorX int
	cursorY int

	// ANSI processing
	ansiConverter *ansi.ColorConverter
	currentStyle  tcell.Style

	// Scrolling
	scrollable      bool
	scrollOffsetRow int // first buffer row shown in the view (user scrollback position)
	scrollOffsetCol int

	// screenTop is the buffer row that is screen row 1 for the server. Cursor
	// addressing (ESC[H, ESC[A, ...) is relative to it, never to the user's
	// scroll position.
	screenTop int
	// follow keeps the view on the live screen; cleared when the user scrolls back
	follow bool

	// ANSI sequence buffering
	buffer    [8192]byte
	bufferLen int

	// Synchronization
	mutex sync.RWMutex

	// Callbacks
	changedFunc func()
	keyHandler  func(*tcell.EventKey) *tcell.EventKey

	// UI wrapper
	wrapper *tview.Flex
}

// NewTerminalView creates a new terminal view
func NewTerminalView() *TerminalView {
	tv := &TerminalView{
		Box:           tview.NewBox(),
		lines:         make([][]rune, 0),
		colors:        make([][]tcell.Style, 0),
		width:         80,
		height:        24,
		scrollable:    true,
		follow:        true,
		ansiConverter: ansi.NewColorConverter(),
	}

	// Apply theme colors
	colors := theme.Current().TerminalColors()
	tv.SetBackgroundColor(colors.Background)

	// Set default style using theme colors instead of hardcoded values
	tv.currentStyle = tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	// Set up standard tview component styling like TextView
	tv.SetBorder(false)             // Start with no border, can be enabled via SetBorder()
	tv.SetBorderPadding(1, 1, 1, 1) // Default padding: 1 row top/bottom, 1 column left/right

	// Create wrapper with theme colors
	tv.wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tv, 0, 1, true)

	// Set up change callback for UI updates
	tv.SetChangedFunc(func() {
		// Trigger redraw when terminal content changes
	})

	return tv
}

// resizeBuffer resizes the internal buffers
func (tv *TerminalView) resizeBuffer(width, height int) {
	tv.width = width
	tv.height = height

	// Resize lines buffer
	if len(tv.lines) < height {
		// Need to add lines
		for len(tv.lines) < height {
			tv.lines = append(tv.lines, make([]rune, width))
			newColorLine := make([]tcell.Style, width)
			// Initialize new lines with terminal default colors, not current style
			colors := theme.Current().TerminalColors()
			defaultStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)
			for i := range newColorLine {
				newColorLine[i] = defaultStyle
			}
			tv.colors = append(tv.colors, newColorLine)
		}
	} else if len(tv.lines) > height {
		// Need to remove lines
		tv.lines = tv.lines[:height]
		tv.colors = tv.colors[:height]
	}

	// Resize each line
	for i := range tv.lines {
		if len(tv.lines[i]) < width {
			// Extend line
			newRunes := make([]rune, width)
			copy(newRunes, tv.lines[i])
			tv.lines[i] = newRunes

			newColors := make([]tcell.Style, width)
			copy(newColors, tv.colors[i])
			// Initialize extended area with terminal default colors, not current style
			colors := theme.Current().TerminalColors()
			defaultStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)
			for j := len(tv.colors[i]); j < width; j++ {
				newColors[j] = defaultStyle
			}
			tv.colors[i] = newColors
		} else if len(tv.lines[i]) > width {
			// Truncate line
			tv.lines[i] = tv.lines[i][:width]
			tv.colors[i] = tv.colors[i][:width]
		}
	}
}

// Write implements io.Writer - processes ANSI sequences and updates terminal
func (tv *TerminalView) Write(p []byte) (n int, err error) {
	tv.mutex.Lock()
	defer tv.mutex.Unlock()

	// Process the data through ANSI sequence handling instead of just appending
	tv.processDataWithANSI(p)

	tv.trimScrollback()

	// Keep the view on the live screen unless the user has scrolled back
	if tv.follow {
		tv.scrollOffsetRow = tv.screenTop
	}

	if tv.changedFunc != nil {
		// Make callback non-blocking to avoid deadlocks
		go tv.changedFunc()
	}

	return len(p), nil
}

// maxScrollbackLines bounds memory use for long sessions
const maxScrollbackLines = 5000

// screenHeight returns the visible height, falling back to the nominal size
// before the first layout.
func (tv *TerminalView) screenHeight() int {
	_, _, _, h := tv.GetInnerRect()
	if h <= 0 {
		h = tv.height
	}
	return h
}

// trackCursor scrolls the live screen down when the cursor moves past its
// bottom row, like a real terminal scrolling.
func (tv *TerminalView) trackCursor() {
	if h := tv.screenHeight(); tv.cursorY >= tv.screenTop+h {
		tv.screenTop = tv.cursorY - h + 1
	}
}

// trimScrollback drops the oldest lines beyond maxScrollbackLines
func (tv *TerminalView) trimScrollback() {
	excess := len(tv.lines) - maxScrollbackLines
	if excess <= 0 {
		return
	}
	tv.lines = append([][]rune(nil), tv.lines[excess:]...)
	tv.colors = append([][]tcell.Style(nil), tv.colors[excess:]...)
	tv.cursorY = max(tv.cursorY-excess, 0)
	tv.screenTop = max(tv.screenTop-excess, 0)
	tv.scrollOffsetRow = max(tv.scrollOffsetRow-excess, 0)
}

// processDataWithANSI processes input data with ANSI sequence handling
func (tv *TerminalView) processDataWithANSI(data []byte) {
	for len(data) > 0 {
		// Add data to buffer
		spaceLeft := len(tv.buffer) - tv.bufferLen
		toAdd := len(data)
		if toAdd > spaceLeft {
			toAdd = spaceLeft
		}

		copy(tv.buffer[tv.bufferLen:], data[:toAdd])
		tv.bufferLen += toAdd
		data = data[toAdd:]

		// Process buffer contents
		consumed := 0
		for consumed < tv.bufferLen {
			bytesConsumed := tv.tryConsumeSequence(tv.buffer[consumed:tv.bufferLen])
			if bytesConsumed > 0 {
				consumed += bytesConsumed
			} else {
				break
			}
		}

		// Remove consumed bytes
		if consumed > 0 {
			copy(tv.buffer[:], tv.buffer[consumed:tv.bufferLen])
			tv.bufferLen -= consumed
		}

		// Safety: force consume if buffer is full
		if tv.bufferLen == len(tv.buffer) && consumed == 0 {
			char, size := utf8.DecodeRune(tv.buffer[:])
			tv.putChar(char)
			copy(tv.buffer[:], tv.buffer[size:tv.bufferLen])
			tv.bufferLen -= size
		}
	}
}

// tryConsumeSequence tries to consume an ANSI sequence or character
func (tv *TerminalView) tryConsumeSequence(data []byte) int {
	if len(data) == 0 {
		return 0
	}

	if data[0] == '\x1b' {
		if len(data) < 2 {
			return 0 // Need more data
		}

		if data[1] == '[' {
			// ANSI escape sequence
			i := 2
			for i < len(data) {
				c := data[i]
				// CSI final byte is any of 0x40-0x7E (letters, '@', '`', '~', ...)
				if c >= 0x40 && c <= 0x7E {
					// Found terminator
					i++
					sequence := data[0:i]
					tv.processANSISequence(sequence)
					return i
				}
				i++
			}
			return 0 // Incomplete sequence
		} else if data[1] == '(' || data[1] == ')' {
			// Character set selection (ESC ( B): ignore
			if len(data) < 3 {
				return 0
			}
			return 3
		} else {
			// Other two-byte escapes (ESC 7, ESC 8, ESC M, ESC c, ...) are not
			// supported; swallow them rather than printing the byte as text
			return 2
		}
	} else {
		// Regular character
		char, size := utf8.DecodeRune(data)
		if char == utf8.RuneError && size == 1 {
			return 1 // Skip invalid byte
		}
		tv.processChar(char)
		return size
	}
}

// processANSISequence handles ANSI escape sequences
func (tv *TerminalView) processANSISequence(sequence []byte) {
	if len(sequence) < 3 || sequence[0] != '\x1b' || sequence[1] != '[' {
		return
	}

	params := string(sequence[2 : len(sequence)-1])
	command := sequence[len(sequence)-1]

	switch command {
	case 'm': // Color/style
		tv.handleColorSequence(params)
	case 'H', 'f': // Cursor position
		tv.handleCursorPosition(params)
	case 'A': // Cursor up
		tv.handleCursorUp(params)
	case 'B': // Cursor down
		tv.handleCursorDown(params)
	case 'C': // Cursor right
		tv.handleCursorRight(params)
	case 'D': // Cursor left
		tv.handleCursorLeft(params)
	case 'J': // Erase display
		tv.handleEraseDisplay(params)
	case 'K': // Erase line
		tv.handleEraseLine(params)
	default:
		// Unknown ANSI command - ignore silently
	}
}

// processChar handles regular characters and control codes
func (tv *TerminalView) processChar(char rune) {
	switch char {
	case '\r': // Carriage return
		tv.cursorX = 0
	case '\n': // Line feed
		tv.newline()
	case '\t': // Tab
		tv.cursorX = ((tv.cursorX / 8) + 1) * 8
		if tv.cursorX >= tv.width {
			tv.cursorX = tv.width - 1
		}
	case '\b': // Backspace
		if tv.cursorX > 0 {
			tv.cursorX--
		}
	default:
		if char >= 32 { // Printable character
			tv.putChar(char)
		}
	}
}

// putChar places a character at the current cursor position
func (tv *TerminalView) putChar(char rune) {
	// Auto-wrap to next line if needed
	if tv.cursorX >= tv.width {
		tv.newline()
		tv.cursorX = 0
	}

	// Expand buffer if needed
	for tv.cursorY >= len(tv.lines) {
		tv.lines = append(tv.lines, make([]rune, tv.width))
		tv.colors = append(tv.colors, make([]tcell.Style, tv.width))
		// Initialize new line with terminal default colors, not current style
		colors := theme.Current().TerminalColors()
		defaultStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)
		for i := range tv.colors[len(tv.colors)-1] {
			tv.colors[len(tv.colors)-1][i] = defaultStyle
		}
	}

	if tv.cursorY >= 0 && tv.cursorY < len(tv.lines) &&
		tv.cursorX >= 0 && tv.cursorX < tv.width {
		tv.lines[tv.cursorY][tv.cursorX] = char
		tv.colors[tv.cursorY][tv.cursorX] = tv.currentStyle
	}

	tv.cursorX++
}

// newline moves to next line
func (tv *TerminalView) newline() {
	tv.cursorY++
	tv.trackCursor()
}

// SetChangedFunc sets the callback for when content changes
func (tv *TerminalView) SetChangedFunc(handler func()) *TerminalView {
	tv.changedFunc = handler
	return tv
}

// SetKeyHandler sets the callback for handling key events
func (tv *TerminalView) SetKeyHandler(handler func(*tcell.EventKey) *tcell.EventKey) *TerminalView {
	tv.keyHandler = handler
	return tv
}

// GetCursor returns current cursor position
func (tv *TerminalView) GetCursor() (int, int) {
	tv.mutex.RLock()
	defer tv.mutex.RUnlock()
	return tv.cursorX, tv.cursorY
}

// GetLineCount returns the number of lines in the terminal
func (tv *TerminalView) GetLineCount() int {
	tv.mutex.RLock()
	defer tv.mutex.RUnlock()
	return len(tv.lines)
}

// Draw renders the terminal view
func (tv *TerminalView) Draw(screen tcell.Screen) {
	tv.mutex.RLock()
	defer tv.mutex.RUnlock()

	tv.Box.DrawForSubclass(screen, tv)
	x, y, width, height := tv.GetInnerRect()

	// If we have no content, just show empty terminal
	if len(tv.lines) == 0 {
		return
	}

	// Debug: show what the first few lines actually contain

	// Note: Auto-scroll logic moved to Write() method to avoid interfering with cursor positioning

	// Calculate visible range
	startRow := tv.scrollOffsetRow
	endRow := startRow + height
	if endRow > len(tv.lines) {
		endRow = len(tv.lines)
	}

	// Draw visible lines
	for row := startRow; row < endRow && row-startRow < height; row++ {
		if row < 0 || row >= len(tv.lines) {
			continue
		}

		screenY := y + (row - startRow)
		line := tv.lines[row]
		colors := tv.colors[row]

		startCol := tv.scrollOffsetCol
		endCol := startCol + width
		if endCol > len(line) {
			endCol = len(line)
		}

		for col := startCol; col < endCol && col-startCol < width; col++ {
			if col < 0 || col >= len(line) {
				continue
			}

			screenX := x + (col - startCol)
			char := line[col]
			style := colors[col]

			if char == 0 {
				char = ' '
			}

			screen.SetContent(screenX, screenY, char, nil, style)
		}
	}
}

// ANSI sequence handlers
func (tv *TerminalView) handleColorSequence(params string) {
	if tv.ansiConverter == nil {
		return
	}

	// Convert ANSI params directly to tcell.Style (much more efficient!)
	tv.currentStyle = tv.ansiConverter.ConvertToTCellStyle(params)
}

func (tv *TerminalView) handleCursorPosition(params string) {
	row, col := 1, 1

	if params != "" {
		parts := strings.Split(params, ";")
		if len(parts) >= 1 {
			if r := parseInt(parts[0]); r > 0 {
				row = r
			}
		}
		if len(parts) >= 2 {
			if c := parseInt(parts[1]); c > 0 {
				col = c
			}
		}
	}

	// Cursor addressing is relative to the live screen, not the user's
	// scrollback position
	tv.cursorY = tv.screenTop + min(row, tv.screenHeight()) - 1
	tv.cursorX = min(col, tv.width) - 1
}

func (tv *TerminalView) handleCursorUp(params string) {
	n := 1
	if params != "" {
		if parsed := parseInt(params); parsed > 0 {
			n = parsed
		}
	}
	tv.cursorY -= n
	if tv.cursorY < tv.screenTop {
		tv.cursorY = tv.screenTop
	}
}

func (tv *TerminalView) handleCursorDown(params string) {
	n := 1
	if params != "" {
		if parsed := parseInt(params); parsed > 0 {
			n = parsed
		}
	}
	tv.cursorY += n
	// Cursor down stops at the bottom row; it doesn't scroll
	if bottom := tv.screenTop + tv.screenHeight() - 1; tv.cursorY > bottom {
		tv.cursorY = bottom
	}
}

func (tv *TerminalView) handleCursorRight(params string) {
	n := 1
	if params != "" {
		if parsed := parseInt(params); parsed > 0 {
			n = parsed
		}
	}
	tv.cursorX += n
	if tv.cursorX > tv.width-1 {
		tv.cursorX = tv.width - 1
	}
}

func (tv *TerminalView) handleCursorLeft(params string) {
	n := 1
	if params != "" {
		if parsed := parseInt(params); parsed > 0 {
			n = parsed
		}
	}
	tv.cursorX -= n
	if tv.cursorX < 0 {
		tv.cursorX = 0
	}
}

func (tv *TerminalView) handleEraseDisplay(params string) {
	n := 0
	if params != "" {
		n = parseInt(params)
	}

	switch n {
	case 0: // Clear from cursor to end of screen
		tv.clearFromCursor()
	case 1: // Clear from beginning to cursor
		tv.clearToCursor()
	case 2: // Clear entire screen
		tv.clearScreen()
	}
}

func (tv *TerminalView) handleEraseLine(params string) {
	n := 0
	if params != "" {
		n = parseInt(params)
	}

	switch n {
	case 0: // Clear from cursor to end of line
		tv.clearLineFromCursor()
	case 1: // Clear from beginning of line to cursor
		tv.clearLineToCursor()
	case 2: // Clear entire line
		tv.clearLine()
	}
}

// Helper function to parse integers
func parseInt(s string) int {
	result := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			result = result*10 + int(r-'0')
		} else {
			break
		}
	}
	return result
}

// Clear helper functions
func (tv *TerminalView) clearFromCursor() {
	if tv.cursorY < 0 || tv.cursorY >= len(tv.lines) {
		return
	}

	// Use terminal default colors for clearing
	colors := theme.Current().TerminalColors()
	clearStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	// Clear from cursor to end of current line
	for x := tv.cursorX; x < tv.width && x < len(tv.lines[tv.cursorY]); x++ {
		tv.lines[tv.cursorY][x] = ' '
		tv.colors[tv.cursorY][x] = clearStyle
	}

	// Clear all lines below
	for y := tv.cursorY + 1; y < len(tv.lines); y++ {
		for x := 0; x < len(tv.lines[y]); x++ {
			tv.lines[y][x] = ' '
			tv.colors[y][x] = clearStyle
		}
	}
}

func (tv *TerminalView) clearToCursor() {
	// Use terminal default colors for clearing
	colors := theme.Current().TerminalColors()
	clearStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	// Clear screen lines above the cursor (not scrollback)
	for y := tv.screenTop; y < tv.cursorY && y < len(tv.lines); y++ {
		for x := 0; x < len(tv.lines[y]); x++ {
			tv.lines[y][x] = ' '
			tv.colors[y][x] = clearStyle
		}
	}

	// Clear from beginning of current line to cursor
	if tv.cursorY >= 0 && tv.cursorY < len(tv.lines) {
		for x := 0; x <= tv.cursorX && x < len(tv.lines[tv.cursorY]); x++ {
			tv.lines[tv.cursorY][x] = ' '
			tv.colors[tv.cursorY][x] = clearStyle
		}
	}
}

func (tv *TerminalView) clearScreen() {
	height := tv.screenHeight()

	// Clear screen keeps old content as scrollback: start a fresh screen of
	// blank lines below it.
	if len(tv.lines) > 0 {
		tv.screenTop = len(tv.lines)
		colors := theme.Current().TerminalColors()
		defaultStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)
		for i := 0; i < height; i++ {
			tv.lines = append(tv.lines, make([]rune, tv.width))
			newColorLine := make([]tcell.Style, tv.width)
			for j := range newColorLine {
				newColorLine[j] = defaultStyle
			}
			tv.colors = append(tv.colors, newColorLine)
		}
	} else {
		tv.screenTop = 0
	}
	tv.scrollOffsetCol = 0

	// ANSI.SYS homes the cursor on ESC[2J
	tv.cursorX = 0
	tv.cursorY = tv.screenTop
}

func (tv *TerminalView) clearLineFromCursor() {
	if tv.cursorY < 0 || tv.cursorY >= len(tv.lines) {
		return
	}

	// Use terminal default colors for clearing
	colors := theme.Current().TerminalColors()
	clearStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	for x := tv.cursorX; x < len(tv.lines[tv.cursorY]); x++ {
		tv.lines[tv.cursorY][x] = ' '
		tv.colors[tv.cursorY][x] = clearStyle
	}
}

func (tv *TerminalView) clearLineToCursor() {
	if tv.cursorY < 0 || tv.cursorY >= len(tv.lines) {
		return
	}

	// Use terminal default colors for clearing
	colors := theme.Current().TerminalColors()
	clearStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	for x := 0; x <= tv.cursorX && x < len(tv.lines[tv.cursorY]); x++ {
		tv.lines[tv.cursorY][x] = ' '
		tv.colors[tv.cursorY][x] = clearStyle
	}
}

func (tv *TerminalView) clearLine() {
	if tv.cursorY < 0 || tv.cursorY >= len(tv.lines) {
		return
	}

	// Use terminal default colors for clearing
	colors := theme.Current().TerminalColors()
	clearStyle := tcell.StyleDefault.Foreground(colors.Foreground).Background(colors.Background)

	for x := 0; x < len(tv.lines[tv.cursorY]); x++ {
		tv.lines[tv.cursorY][x] = ' '
		tv.colors[tv.cursorY][x] = clearStyle
	}
}

// GetWrapper returns the wrapper component
func (tv *TerminalView) GetWrapper() *tview.Flex {
	return tv.wrapper
}

// UpdateContent triggers a redraw
func (tv *TerminalView) UpdateContent() {
	// The TerminalView handles its own updates internally
}

// ScrollTo scrolls to specific position
func (tv *TerminalView) ScrollTo(row, column int) *TerminalView {
	tv.mutex.Lock()
	defer tv.mutex.Unlock()

	tv.scrollOffsetRow = int(math.Max(0, float64(row)))
	tv.scrollOffsetCol = int(math.Max(0, float64(column)))
	return tv
}

// GetScrollOffset returns current scroll position
func (tv *TerminalView) GetScrollOffset() (row, column int) {
	tv.mutex.RLock()
	defer tv.mutex.RUnlock()
	return tv.scrollOffsetRow, tv.scrollOffsetCol
}

// SetScrollable sets whether the view can be scrolled
func (tv *TerminalView) SetScrollable(scrollable bool) *TerminalView {
	tv.scrollable = scrollable
	return tv
}

// SetBackgroundColor sets the background color
func (tv *TerminalView) SetBackgroundColor(color tcell.Color) *TerminalView {
	tv.Box.SetBackgroundColor(color)
	return tv
}

// SetBorder sets whether to show a border
func (tv *TerminalView) SetBorder(show bool) *TerminalView {
	tv.Box.SetBorder(show)
	return tv
}

// Clear clears all content
func (tv *TerminalView) Clear() *TerminalView {
	tv.mutex.Lock()
	defer tv.mutex.Unlock()

	tv.lines = tv.lines[:0]
	tv.colors = tv.colors[:0]
	tv.cursorX = 0
	tv.cursorY = 0
	tv.scrollOffsetRow = 0
	tv.scrollOffsetCol = 0
	tv.screenTop = 0
	tv.follow = true

	return tv
}

// InputHandler handles key events for terminal scrolling
func (tv *TerminalView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return tv.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		switch event.Key() {
		case tcell.KeyPgUp, tcell.KeyPgDn:
			tv.scrollPage(event.Key() == tcell.KeyPgUp)
			return
		}

		// Not holding tv.mutex here: the key handler may write to this view
		if tv.keyHandler != nil {
			if result := tv.keyHandler(event); result == nil {
				return
			}
		}
		if tv.Box.InputHandler() != nil {
			tv.Box.InputHandler()(event, setFocus)
		}
	})
}

// scrollPage scrolls the view by two-thirds of a page through scrollback
func (tv *TerminalView) scrollPage(up bool) {
	tv.mutex.Lock()
	defer tv.mutex.Unlock()

	scrollAmount := max(tv.screenHeight()*2/3, 1)
	if up {
		tv.scrollOffsetRow = max(tv.scrollOffsetRow-scrollAmount, 0)
		tv.follow = tv.scrollOffsetRow >= tv.screenTop
		return
	}

	tv.scrollOffsetRow += scrollAmount
	if tv.scrollOffsetRow >= tv.screenTop {
		// Back at the live screen: resume following output
		tv.scrollOffsetRow = tv.screenTop
		tv.follow = true
	}
}
