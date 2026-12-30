package check

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/lolpopach/widecheck/internal/term"
)

// edgeOutcome of typing over the right edge of the input.
type edgeOutcome struct {
	ok     bool
	weak   bool   // deleting does not bring the same screens back: the program scrolls sideways
	what   string // edge, back, died, full, or rows: they could not be followed
	margin map[int]bool
	do     string
	before snapshot
	after  snapshot
	want   snapshot // for back: the screen as it was
	n      int      // characters typed when it broke
	why    string
}

// beforeCaret returns the character just left of the caret.
func beforeCaret(sn snapshot, x, y int) string {
	row := sn.cells[y]
	x = min(x, len(row))
	if x <= 0 {
		return ""
	}
	for x--; x > 0 && row[x].W == 0; x-- {
	}
	return row[x].S
}

// frame reports whether a cell is empty or part of a border or prompt around
// the input: a line, a bracket, any ASCII sign.
func frame(c term.Cell) bool {
	r, _ := utf8.DecodeRuneInString(c.S)
	return strings.TrimSpace(c.S) == "" || r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r) || r >= 0x2500 && r < 0x25a0
}

// endOfRowAbove returns the last character of the row above, if the caret waits
// at the start of an empty row: that is where it belongs when a row is full.
// Where rows start is known from ASCII text; nil accepts any column.
func endOfRowAbove(sn snapshot, x, y, indent int, margins map[int]bool) string {
	if y == 0 || margins != nil && x > indent && !margins[x] {
		return ""
	}
	for i, c := range sn.cells[y] {
		if r, _ := utf8.DecodeRuneInString(c.S); unicode.IsLetter(r) || i >= x && !frame(c) {
			return ""
		}
	}
	row := sn.cells[y-1]
	for i := len(row) - 1; i >= 0; i-- {
		if row[i].W > 0 && !frame(row[i]) {
			return row[i].S
		}
	}
	return ""
}

// follows reports whether the last typed character is just before the caret.
func follows(sn snapshot, last string, c caret, indent int, margins map[int]bool) bool {
	if c.exact() && inside(sn) {
		return false
	}
	last = norm.NFC.String(last)
	is := func(x, y int) bool {
		return norm.NFC.String(beforeCaret(sn, x, y)) == last || norm.NFC.String(endOfRowAbove(sn, x, y, indent, margins)) == last
	}
	if c.real && (is(sn.x-c.off, sn.y) || is(sn.x, sn.y)) {
		return true
	}
	if c.exact() {
		// A full row: some programs leave the cursor on the last character.
		row := sn.cells[sn.y]
		if sn.x == len(row)-1 {
			x := sn.x
			for x > 0 && row[x].W == 0 {
				x--
			}
			return norm.NFC.String(row[x].S) == last
		}
		return false
	}
	if !c.drawn {
		return false
	}
	for y, row := range sn.cells { // a drawn caret: any inverse cell right after the character
		for x := range row {
			if drawnAt(sn, x, y) && is(x, y) {
				return true
			}
		}
	}
	return false
}

// edge types until the text is about one and a half rows long, then deletes
// back over the edge. A wide character does not fit into one last column, so
// programs that count characters go wrong here. control is nil when this is
// the ASCII run, which types two letters at a time.
func (s *session) edge(units []string, lead string, c caret, control *edgeOutcome, limit int) edgeOutcome {
	if lead != "" {
		s.send(lead)
	}
	var shots []snapshot
	var ends []string // the last character typed before each of them
	all := term.Clusters(lead)
	prev, _ := s.snap()
	var margins map[int]bool // nil in the ASCII run, which finds them
	learned := map[int]bool{}
	if control != nil {
		margins = control.margin
	}
	typed := term.Clusters(join(units))
	w := 0
	for n := 0; w < limit; n++ {
		u := units[n%len(units)]
		w += s.width(u)
		s.send(u)
		all = append(all, term.Clusters(u)...)
		last := all[len(all)-1]
		sn, ok, _ := s.await(func(sn snapshot) bool { return follows(sn, last, c, s.x0, margins) }, s.patience)
		if s.dead() {
			return edgeOutcome{what: "died", before: prev, after: sn, n: n + 1, why: s.exit, do: "typed " + units[0] + "… past the right edge"}
		}
		if !ok && sn.same(prev) && sn.x == prev.x && sn.y == prev.y {
			return edgeOutcome{what: "full", do: "typed one more character: " + u}
		}
		if !ok {
			return edgeOutcome{what: "edge", before: prev, after: sn, n: n + 1, do: "typed one more character: " + u}
		}
		if control == nil && c.real && sn.x < prev.x { // a new row
			x := sn.x - c.off
			for i := len(all) - 1; i >= 0 && x > 0 && sn.cells[sn.y][x-1].S == all[i]; i-- {
				x--
			}
			learned[x] = true
		}
		shots, ends = append(shots, sn), append(ends, last)
		prev = sn
	}
	if control == nil && c.real { // what was learned must explain the whole run
		for i, sn := range shots {
			if !follows(sn, ends[i], c, s.x0, learned) {
				return edgeOutcome{what: "rows"}
			}
		}
	}
	weak := control != nil && control.weak
	back1 := (w - s.app.Cols + 24) / s.width(units[0])
	for i := len(shots) - 2; i >= max(0, len(shots)-1-back1); i-- {
		for range term.Clusters(units[(i+1)%len(units)]) {
			s.send(back)
		}
		at := func(sn snapshot) bool { return follows(sn, ends[i], c, s.x0, margins) }
		sn, ok, _ := s.await(func(sn snapshot) bool { return s.restored(sn, shots[i], typed) || weak && at(sn) }, s.patience)
		if !ok && control == nil && at(sn) {
			weak, ok = true, true
		}
		if s.dead() {
			return edgeOutcome{what: "died", before: prev, after: sn, n: i + 1, why: s.exit, do: "typed past the right edge, then pressed Backspace"}
		}
		if !ok {
			return edgeOutcome{what: "back", before: prev, after: sn, want: shots[i], n: i + 1, do: "pressed Backspace"}
		}
		prev = sn
	}
	return edgeOutcome{ok: true, weak: weak, margin: learned}
}

// typedAt reports whether column x holds a wide character that looks like typed
// text: it has the colour of the first character of the input.
func (s *session) typedAt(sn snapshot, x, y int, typed []string) bool {
	c := sn.cells[y][x]
	return c.W == 2 && c.Style == s.style && slices.Contains(typed, c.S)
}

// copies counts the typed wide characters on the screen.
func (s *session) copies(sn snapshot, typed []string) (n int) {
	for y, row := range sn.cells {
		for x := range row {
			if s.typedAt(sn, x, y, typed) {
				n++
			}
		}
	}
	return
}

// prompts counts the rows that have the prompt and typed characters.
func (s *session) prompts(sn snapshot, typed []string) (n int) {
	for _, row := range sn.cells {
		if rowText(row[:s.x0]) == s.prompt && slices.ContainsFunc(row[s.x0:], func(c term.Cell) bool { return c.W == 2 && slices.Contains(typed, c.S) }) {
			n++
		}
	}
	return
}

// inside reports whether the cursor is between the two columns of a character.
// In the last column it is right: that is where terminals stop it.
func inside(sn snapshot) bool {
	return sn.x < len(sn.cells[sn.y])-1 && sn.cells[sn.y][sn.x].W == 0
}

// twice is how many characters too many must be on the screen before text
// counts as shown twice: a program may mention a few of them elsewhere.
const twice = 5

// edgeCause names the mistake that explains a wrong screen, or returns "".
func (s *session) edgeCause(e edgeOutcome, c caret, typed []string) string {
	sn := e.after
	switch e.what {
	case "died":
		return "A line became wider than the screen because its width was counted in characters."
	case "edge": // the text ends at the cursor, so none of it may be right of the cursor
		if !c.exact() {
			return ""
		}
		wrong := inside(sn)
		for x := sn.x; x < len(sn.cells[sn.y]); x++ {
			wrong = wrong || s.typedAt(sn, x, sn.y, typed)
		}
		if wrong {
			return "The width of the line was counted without the columns of wide characters, or without the empty column left where one did not fit."
		}
	case "back":
		// the text a second time, behind a second prompt
		if n := s.copies(sn, typed); n >= max(s.copies(e.want, typed), e.n)+twice && s.prompts(sn, typed) > s.prompts(e.want, typed) {
			return "The number of rows or columns to redraw was counted in characters."
		}
	}
	return ""
}
