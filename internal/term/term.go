// Package term is a small terminal emulator that keeps a grid of cells. Its
// width rule is a parameter, which is why widecheck does not use an existing
// one. testdata/xterm.json.gz holds byte streams of real programs together with
// the screen xterm.js drew for them; the tests compare the two.
package term

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Cell is one column of one row. A wide character is a cell with W 2 followed
// by a cell with W 0.
type Cell struct {
	S       string
	W       int
	Inverse bool
	Style   string // text colour and faintness, as written
}

var blank = Cell{S: " ", W: 1}

type cursor struct {
	x, y    int
	pending bool // the last column was written; the next character wraps
	inverse bool
	faint   bool
	colour  string
	origin  bool
	charset [2]byte
	shift   int
}

type screen struct {
	rows  [][]Cell
	saved cursor
}

// Term is the emulator. Write bytes to it, read cells and the cursor back.
type Term struct {
	Cols, Rows int
	Model      Model
	// Tmux follows tmux 3.6 where it differs from xterm.js: a full row keeps
	// the cursor behind its last column, and a wide character stays on screen
	// when only its second column is erased.
	Tmux bool
	// Reply receives answers to the program's questions (cursor position,
	// device attributes, modes).
	Reply func([]byte)

	Hidden         bool
	BracketedPaste bool
	AppCursor      bool
	Sync           bool // mode 2026: the program is in the middle of a redraw
	legacy         bool // mode 2027 was turned off: count code points after all

	main, alt   screen
	s           *screen
	c           cursor
	top, bottom int
	noWrap      bool
	insert      bool
	tabs        map[int]bool
	last        string
	title       string

	state   int
	params  []byte
	str     []byte
	utf     []byte
	canJoin bool // the character left of the cursor was printed last
}

const (
	ground = iota
	escape
	csi
	osc // also DCS, APC, PM and SOS: skipped until ST
	oscEsc
	charset
	hash
)

// New returns an empty terminal.
func New(cols, rows int, m Model) *Term {
	t := &Term{Cols: cols, Rows: rows, Model: m, Reply: func([]byte) {}}
	t.reset()
	return t
}

func (t *Term) reset() {
	t.main.rows, t.alt.rows = t.grid(), t.grid()
	t.s = &t.main
	t.c = cursor{charset: [2]byte{'B', 'B'}}
	t.main.saved, t.alt.saved = t.c, t.c
	t.top, t.bottom = 0, t.Rows-1
	t.noWrap, t.insert, t.Hidden, t.BracketedPaste, t.AppCursor, t.Sync, t.legacy = false, false, false, false, false, false, false
	t.tabs = map[int]bool{}
	for x := 8; x < t.Cols; x += 8 {
		t.tabs[x] = true
	}
}

func (t *Term) grid() [][]Cell {
	g := make([][]Cell, t.Rows)
	for i := range g {
		g[i] = t.line()
	}
	return g
}

func (t *Term) line() []Cell {
	l := make([]Cell, t.Cols)
	for i := range l {
		l[i] = blank
	}
	return l
}

// Widths is the width rule in force: Model, unless the program chose another.
func (t *Term) Widths() Model {
	if t.legacy {
		return CodePoint
	}
	return t.Model
}

// Cursor returns the column and row. The column equals Cols when the last
// column was just written and the next character will wrap.
func (t *Term) Cursor() (x, y int) {
	if t.c.pending {
		return t.Cols, t.c.y
	}
	return t.c.x, t.c.y
}

// Grid returns a copy of the visible cells.
func (t *Term) Grid() [][]Cell {
	g := make([][]Cell, t.Rows)
	for y, r := range t.s.rows {
		g[y] = append([]Cell(nil), r...)
	}
	return g
}

// Write feeds program output to the terminal. It never fails.
func (t *Term) Write(p []byte) (int, error) {
	for _, b := range p {
		t.byte(b)
	}
	return len(p), nil
}

func (t *Term) byte(b byte) {
	if t.state == osc || t.state == oscEsc {
		switch {
		case b == 0x07 && t.state == osc, b == '\\' && t.state == oscEsc:
			t.endString()
			t.state = ground
		case b == 0x1b:
			t.state = oscEsc
		case t.state == oscEsc: // not ST: the string was cut short by a new sequence
			t.state = escape
			t.byte(b)
		case b == 0x18 || b == 0x1a:
			t.state = ground
		default:
			if len(t.str) < 256 {
				t.str = append(t.str, b)
			}
		}
		return
	}
	if len(t.utf) > 0 || (b >= 0x80 && t.state == ground) {
		if len(t.utf) > 0 && b&0xc0 != 0x80 { // the character was cut short
			t.utf = nil
			t.print(utf8.RuneError)
			t.byte(b)
			return
		}
		t.utf = append(t.utf, b)
		if utf8.FullRune(t.utf) {
			r, n := utf8.DecodeRune(t.utf)
			rest := t.utf[n:]
			t.utf = nil
			t.print(r)
			for _, c := range rest {
				t.byte(c)
			}
		}
		return
	}
	if b < 0x20 {
		t.control(b)
		return
	}
	switch t.state {
	case ground:
		if b != 0x7f {
			t.print(rune(b))
		}
	case escape:
		t.esc(b)
	case charset:
		if len(t.params) > 0 && (t.params[0] == '(' || t.params[0] == ')') {
			t.c.charset[t.params[0]-'('] = b
		}
		t.state = ground
	case hash:
		t.state = ground
	case csi:
		if b >= 0x40 && b <= 0x7e {
			t.state = ground
			t.csi(b)
		} else if len(t.params) < 256 {
			t.params = append(t.params, b)
		}
	}
}

func (t *Term) endString() {
	s := string(t.str)
	switch {
	case s == "]10;?":
		t.Reply([]byte("\x1b]10;rgb:ffff/ffff/ffff\x1b\\"))
	case s == "]11;?":
		t.Reply([]byte("\x1b]11;rgb:0000/0000/0000\x1b\\"))
	}
}

func (t *Term) control(b byte) {
	switch b {
	case 0x1b:
		t.state, t.params = escape, nil
	case 0x18, 0x1a:
		t.state = ground
	case '\r':
		t.move(0, t.c.y)
	case '\n', 0x0b, 0x0c:
		t.index()
	case '\b':
		t.move(t.behind()-1, t.c.y)
	case '\t':
		t.tab(1)
	case 0x0e:
		t.c.shift = 1
	case 0x0f:
		t.c.shift = 0
	}
}

func (t *Term) esc(b byte) {
	t.state = ground
	switch b {
	case '[':
		t.state, t.params = csi, nil
	case ']', 'P', '_', '^', 'X':
		t.state, t.str = osc, []byte{b}
	case '(', ')', '*', '+', '-', '.', '/', '%', ' ':
		t.state, t.params = charset, []byte{b}
	case '#':
		t.state = hash
	case '7':
		t.s.saved = t.c
	case '8':
		t.restore(t.s.saved)
	case 'D':
		t.index()
	case 'E':
		t.move(0, t.c.y)
		t.index()
	case 'M':
		if t.c.y == t.top {
			t.scroll(-1)
		} else {
			t.c.y = max(0, t.c.y-1)
		}
		t.leaveRow()
	case 'H':
		t.tabs[t.c.x] = true
	case 'c':
		t.reset()
	}
}

func (t *Term) move(x, y int) {
	t.c.x, t.c.y, t.c.pending = min(max(x, 0), t.Cols-1), min(max(y, 0), t.Rows-1), false
	t.canJoin = false
}

// behind is the column of the cursor; tmux counts a full row as one more.
func (t *Term) behind() int {
	if t.Tmux && t.c.pending {
		return t.Cols
	}
	return t.c.x
}

// leaveRow is what a line feed does to a cursor that waits behind a full row.
func (t *Term) leaveRow() {
	t.canJoin = false
	t.c.pending = t.c.pending && t.Tmux
}

func (t *Term) restore(c cursor) {
	t.c = c
	t.c.pending, t.canJoin = false, false
}

func (t *Term) index() {
	t.leaveRow()
	if t.c.y == t.bottom {
		t.scroll(1)
	} else if t.c.y < t.Rows-1 {
		t.c.y++
	}
}

func (t *Term) scroll(n int) { t.shiftLines(t.top, n) }

// shiftLines moves the lines from top to the bottom margin up (n > 0) or down.
func (t *Term) shiftLines(top, n int) {
	r := t.s.rows[top : t.bottom+1]
	for ; n > 0; n-- {
		copy(r, r[1:])
		r[len(r)-1] = t.line()
	}
	for ; n < 0; n++ {
		copy(r[1:], r)
		r[0] = t.line()
	}
}

func (t *Term) tab(n int) {
	if t.c.pending && n > 0 {
		return
	}
	x := t.c.x
	for ; n > 0; n-- {
		for x++; x < t.Cols-1 && !t.tabs[x]; x++ {
		}
	}
	for ; n < 0; n++ {
		for x--; x > 0 && !t.tabs[x]; x-- {
		}
	}
	t.move(x, t.c.y)
}

const graphics = "◆▒␉␌␍␊°±␤␋┘┐┌└┼⎺⎻─⎼⎽├┤┴┬│≤≥π≠£·"

func (t *Term) print(r rune) {
	if r >= 0x80 && r < 0xa0 { // xterm.js obeys these control characters, tmux does not
		if !t.Tmux {
			t.esc(byte(r - 0x40))
		}
		return
	}
	if t.c.charset[t.c.shift] == '0' && r >= '`' && r <= '~' {
		r = []rune(graphics)[r-'`']
	}
	if t.join(r) {
		return
	}
	t.put(string(r), RuneWidth(r))
}

// maxCell keeps a flood of combining marks from growing one cell without end.
// The longest emoji sequences need about 40 bytes.
const maxCell = 128

// join adds r to the character left of the cursor, if the model says both form
// one character. A mark joins it wherever the cursor came from, as in tmux;
// xterm.js gives a mark its own column after a cursor or colour sequence.
func (t *Term) join(r rune) bool {
	w := RuneWidth(r)
	x, y := t.c.x-1, t.c.y
	if t.c.pending {
		x = t.c.x
	}
	if x >= 0 && t.s.rows[y][x].W == 0 {
		x--
	}
	if x < 0 || !t.canJoin && (w > 0 || t.s.rows[y][x].S == " ") {
		return w == 0
	}
	c := &t.s.rows[y][x]
	if w > 0 && (t.Widths() == CodePoint || w == 1 && r < 0x300) {
		return false
	}
	if len(c.S)+utf8.RuneLen(r) > maxCell {
		return w == 0
	}
	if t.Widths() == Cluster && len(Clusters(c.S+string(r))) > 1 {
		return w == 0
	}
	c.S += string(r)
	if n := clusterWidth(c.S); t.Widths() == Cluster && n > c.W && c.W == 1 && x+1 < t.Cols { // a variation selector made it wide
		s := c.S
		t.move(x, y)
		t.put(s, n)
	}
	return true
}

func (t *Term) put(s string, w int) {
	if w > t.Cols {
		return
	}
	if t.c.pending || t.c.x+w > t.Cols {
		switch {
		case t.noWrap && w > 1:
			return
		case t.noWrap:
			t.c.pending = false
		default:
			if !t.c.pending && !t.Tmux { // a wide character leaves the last column empty
				t.erase(t.c.y, t.c.x, t.Cols)
			}
			t.c.x, t.c.pending = 0, false
			t.index()
		}
	}
	x, y := t.c.x, t.c.y
	row := t.s.rows[y]
	if t.insert {
		t.insertCells(w)
	}
	t.split(row, x)
	t.split(row, x+w)
	style := t.c.colour
	if t.c.faint {
		style += " faint"
	}
	row[x] = Cell{s, w, t.c.inverse, style}
	if w == 2 {
		row[x+1] = Cell{"", 0, t.c.inverse, style}
	}
	t.canJoin, t.last = true, s
	if x+w >= t.Cols {
		t.c.x, t.c.pending = t.Cols-1, !(t.noWrap && t.Tmux)
	} else {
		t.c.x = x + w
	}
}

// split removes the wide character that a write or an erase starting at column
// x would cut in half. Terminals do not keep half a character.
func (t *Term) split(row []Cell, x int) {
	if x > 0 && x < len(row) && row[x].W == 0 {
		row[x-1], row[x] = blank, blank
	}
}

func (t *Term) erase(y, from, to int) {
	row := t.s.rows[y]
	from, to = max(from, 0), min(to, t.Cols)
	if from >= to {
		return
	}
	if t.Tmux && row[from].W == 0 {
		if from++; from >= to {
			return
		}
	}
	t.split(row, from)
	t.split(row, to)
	for x := from; x < to; x++ {
		row[x] = blank
	}
}

func (t *Term) insertCells(n int) {
	row, x := t.s.rows[t.c.y], t.c.x
	n = min(n, t.Cols-x)
	t.split(row, x)
	t.split(row, t.Cols-n)
	copy(row[x+n:], row[x:t.Cols-n])
	for i := x; i < x+n; i++ {
		row[i] = blank
	}
}

func (t *Term) deleteCells(n int) {
	row, x := t.s.rows[t.c.y], t.c.x
	n = min(n, t.Cols-x)
	t.split(row, x)
	t.split(row, x+n)
	copy(row[x:], row[x+n:])
	for i := t.Cols - n; i < t.Cols; i++ {
		row[i] = blank
	}
}

func (t *Term) csi(final byte) {
	p := string(t.params)
	private := ""
	if p != "" && strings.ContainsRune("?><=", rune(p[0])) {
		private, p = p[:1], p[1:]
	}
	inter := ""
	for p != "" && p[len(p)-1] >= 0x20 && p[len(p)-1] <= 0x2f {
		inter, p = p[len(p)-1:]+inter, p[:len(p)-1]
	}
	var a []int
	for _, f := range strings.Split(p, ";") {
		n, _ := strconv.Atoi(strings.SplitN(f, ":", 2)[0])
		a = append(a, min(n, 9999))
	}
	arg := func(i, def int) int {
		if i < len(a) && a[i] > 0 {
			return a[i]
		}
		return def
	}
	n := arg(0, 1)
	if private+inter != "" {
		t.csiPrivate(private, inter, final, a)
		return
	}
	if t.c.pending && strings.ContainsRune("X@P", rune(final)) {
		if t.Tmux {
			return
		}
		t.c.pending = false
	}
	x, y := t.c.x, t.c.y
	row0, rowMax := 0, t.Rows-1
	if t.c.origin {
		row0, rowMax = t.top, t.bottom
	}
	switch final {
	case 'A', 'F':
		lim := 0
		if y >= t.top {
			lim = t.top
		}
		if final == 'F' {
			x = 0
		}
		t.move(x, max(y-n, lim))
	case 'B', 'e', 'E':
		lim := t.Rows - 1
		if y <= t.bottom {
			lim = t.bottom
		}
		if final == 'E' {
			x = 0
		}
		t.move(x, min(y+n, lim))
	case 'C', 'a':
		t.move(x+n, y)
	case 'D':
		t.move(t.behind()-n, y)
	case 'G', '`':
		t.move(n-1, y)
	case 'd':
		t.move(x, min(row0+n-1, rowMax))
	case 'H', 'f':
		t.move(arg(1, 1)-1, min(row0+n-1, rowMax))
	case 'I':
		t.tab(n)
	case 'Z':
		t.tab(-n)
	case 'J':
		switch a[0] {
		case 0:
			if !t.c.pending {
				t.erase(y, x, t.Cols)
			}
			for i := y + 1; i < t.Rows; i++ {
				t.erase(i, 0, t.Cols)
			}
		case 1:
			for i := 0; i < y; i++ {
				t.erase(i, 0, t.Cols)
			}
			t.erase(y, 0, x+1)
		case 2:
			for i := 0; i < t.Rows; i++ {
				t.erase(i, 0, t.Cols)
			}
		}
	case 'K':
		switch a[0] {
		case 0:
			if !t.c.pending {
				t.erase(y, x, t.Cols)
			}
		case 1:
			t.erase(y, 0, x+1)
		case 2:
			t.erase(y, 0, t.Cols)
		}
	case 'X':
		t.erase(y, x, x+n)
	case '@':
		t.insertCells(n)
	case 'P':
		t.deleteCells(n)
	case 'L', 'M':
		if y >= t.top && y <= t.bottom {
			n = min(n, t.bottom-y+1)
			if final == 'L' {
				n = -n
			}
			t.shiftLines(y, n)
			if !t.Tmux {
				t.move(0, y)
			}
		}
	case 'S':
		t.scroll(min(n, t.Rows))
	case 'T':
		t.scroll(-min(n, t.Rows))
	case 'b':
		if t.last != "" {
			for i := 0; i < min(n, t.Cols*t.Rows); i++ {
				t.put(t.last, t.Widths().Width(t.last))
			}
		}
	case 'g':
		if a[0] == 3 {
			t.tabs = map[int]bool{}
		} else {
			delete(t.tabs, x)
		}
	case 'h', 'l':
		if a[0] == 4 {
			t.insert = final == 'h'
		}
	case 'm':
		t.sgr(p)
	case 'n':
		if a[0] == 6 {
			t.Reply(fmt.Appendf(nil, "\x1b[%d;%dR", y-row0+1, x+1))
		} else if a[0] == 5 {
			t.Reply([]byte("\x1b[0n"))
		}
	case 'c':
		t.Reply([]byte("\x1b[?62;22c"))
	case 'r':
		top, bottom := n-1, arg(1, t.Rows)-1
		if bottom = min(bottom, t.Rows-1); top < bottom {
			t.top, t.bottom = top, bottom
			t.move(0, 0)
			if t.c.origin {
				t.move(0, top)
			}
		}
	case 's':
		t.s.saved = t.c
	case 'u':
		t.restore(t.s.saved)
	case 't':
		if a[0] == 18 {
			t.Reply(fmt.Appendf(nil, "\x1b[8;%d;%dt", t.Rows, t.Cols))
		}
	}
}

func (t *Term) sgr(p string) {
	f := strings.Split(p, ";")
	for i := 0; i < len(f); i++ {
		from := i
		switch c := strings.TrimLeft(f[i], "0"); c {
		case "": // 0 or nothing
			t.c.inverse, t.c.faint, t.c.colour = false, false, ""
		case "2":
			t.c.faint = true
		case "22":
			t.c.faint = false
		case "7", "27":
			t.c.inverse = c == "7"
		case "39":
			t.c.colour = ""
		case "38", "48", "58": // a colour in several numbers, which may look like 7
			if i+1 < len(f) && f[i+1] == "5" {
				i += 2
			} else if i+1 < len(f) && f[i+1] == "2" {
				i += 4
			}
			if c == "38" {
				t.c.colour = strings.Join(f[from:min(i+1, len(f))], ";")
			}
		default:
			if n, _ := strconv.Atoi(c); n >= 30 && n < 38 || n >= 90 && n < 98 || strings.HasPrefix(c, "38:") {
				t.c.colour = c
			}
		}
	}
}

func (t *Term) csiPrivate(private, inter string, final byte, a []int) {
	switch {
	case inter == "!" && final == 'p': // soft reset
		t.c.origin, t.c.inverse, t.insert, t.noWrap, t.Hidden, t.AppCursor = false, false, false, false, false, false
		t.top, t.bottom = 0, t.Rows-1
	case private == ">" && final == 'c':
		t.Reply([]byte("\x1b[>0;0;0c"))
	case private == "?" && inter == "$" && final == 'p':
		t.Reply(fmt.Appendf(nil, "\x1b[?%d;%d$y", a[0], t.mode(a[0])))
	case private == "?" && inter == "" && final == 'n' && a[0] == 6:
		t.Reply(fmt.Appendf(nil, "\x1b[?%d;%dR", t.c.y+1, t.c.x+1))
	case private == "?" && inter == "" && (final == 'J' || final == 'K'):
		t.params = []byte(strconv.Itoa(a[0]))
		t.csi(final)
	case private == "?" && inter == "" && (final == 'h' || final == 'l'):
		for _, m := range a {
			t.setMode(m, final == 'h')
		}
	}
}

// mode answers "is this mode known": 1 set, 2 reset, 0 unknown.
func (t *Term) mode(m int) int {
	is := func(b bool) int {
		if b {
			return 1
		}
		return 2
	}
	switch m {
	case 1:
		return is(t.AppCursor)
	case 7:
		return is(!t.noWrap)
	case 25:
		return is(!t.Hidden)
	case 1049:
		return is(t.s == &t.alt)
	case 2004:
		return is(t.BracketedPaste)
	case 2026:
		return is(t.Sync)
	case 2027:
		if t.Model == Cluster {
			return is(!t.legacy)
		}
	}
	return 0
}

func (t *Term) setMode(m int, on bool) {
	switch m {
	case 1:
		t.AppCursor = on
	case 6:
		t.c.origin = on
		t.move(0, 0)
		if on {
			t.move(0, t.top)
		}
	case 7:
		t.noWrap = !on
	case 25:
		t.Hidden = !on
	case 47, 1047, 1049:
		if m == 1049 && on {
			t.main.saved = t.c
		}
		if on && t.s == &t.main {
			t.alt.rows = t.grid()
			t.s = &t.alt
		} else if !on {
			t.s = &t.main
		}
		if m == 1049 && !on {
			t.restore(t.main.saved)
		}
		t.canJoin = false
	case 1048:
		if on {
			t.s.saved = t.c
		} else {
			t.restore(t.s.saved)
		}
	case 2004:
		t.BracketedPaste = on
	case 2026:
		t.Sync = on
	case 2027:
		t.legacy = !on && t.Model == Cluster
	}
}
