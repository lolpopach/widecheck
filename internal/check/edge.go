package check

import (
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/lolpopach/widecheck/internal/term"
)

// edgeOutcome of typing over the right edge of the input.
type edgeOutcome struct {
	ok     bool
	weak   bool   // deleting does not bring the same screens back: the program scrolls sideways
	what   string // edge, back or died
	do     string
	before snapshot
	after  snapshot
	want   snapshot // for back: the screen as it was
	n      int      // characters typed when it broke
	why    string
}

// beforeCaret returns the character just left of the caret. At the start of a
// row it is the last one of the row above, where a wide character that did not
// fit leaves one empty column.
// So does a row that starts with a continuation prompt no wider than indent.
func beforeCaret(sn snapshot, x, y, indent int) string {
	row := sn.cells[y]
	x = min(x, len(row))
	if x <= 0 || x <= indent && y > 0 && full(sn.cells[y-1]) && sn.from(x, y) == "" {
		if y == 0 {
			return ""
		}
		y--
		row = sn.cells[y]
		x = len(row)
		if row[x-1].S == " " {
			x--
		}
	}
	for x--; x > 0 && row[x].W == 0; x-- {
	}
	return row[x].S
}

// full reports whether a row has text up to its last column.
func full(row []term.Cell) bool { return strings.TrimSpace(row[len(row)-1].S) != "" || row[len(row)-1].W == 0 }

// follows reports whether the last typed character is just left of the caret.
func follows(sn snapshot, last string, c caret, indent int) bool {
	is := func(x, y int) bool { return norm.NFC.String(beforeCaret(sn, x, y, indent)) == norm.NFC.String(last) }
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
			return norm.NFC.String(row[x].S) == norm.NFC.String(last)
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
func (s *session) edge(units []string, lead string, c caret, control *edgeOutcome) edgeOutcome {
	if lead != "" {
		s.send(lead)
	}
	limit := s.app.Cols + s.app.Cols/3
	var shots []snapshot
	prev, _ := s.snap()
	w := 0
	for n := 0; w < limit; n++ {
		u := units[n%len(units)]
		w += s.term.Model.Width(u)
		s.send(u)
		all := term.Clusters(u)
		last := all[len(all)-1]
		sn, ok, _ := s.await(func(sn snapshot) bool { return follows(sn, last, c, s.x0) }, patience)
		if s.dead() {
			return edgeOutcome{what: "died", before: prev, after: sn, n: n + 1, why: s.exit, do: "typed " + units[0] + "… past the right edge"}
		}
		if !ok {
			return edgeOutcome{what: "edge", before: prev, after: sn, n: n + 1, do: "typed one more character: " + u}
		}
		shots = append(shots, sn)
		prev = sn
	}
	weak := control != nil && control.weak
	back1 := (w - s.app.Cols + 24) / s.term.Model.Width(units[0])
	for i := len(shots) - 2; i >= max(0, len(shots)-1-back1); i-- {
		for range term.Clusters(units[(i+1)%len(units)]) {
			s.send(back)
		}
		all := term.Clusters(units[i%len(units)])
		at := func(sn snapshot) bool { return follows(sn, all[len(all)-1], c, s.x0) }
		sn, ok, _ := s.await(func(sn snapshot) bool { return sn.same(shots[i]) || weak && at(sn) }, patience)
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
	return edgeOutcome{ok: true, weak: weak}
}
