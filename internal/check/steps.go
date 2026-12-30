package check

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/lolpopach/widecheck/internal/term"
)

// step is one key press (or one write) and what the screen must show after it.
type step struct {
	do     string   // what we did, in words
	send   []string // one write each, 15 ms apart
	text   string   // the input must show exactly this
	before string   // the text left of the caret: gives its column
	gone   string   // the row of the input must not show this any more
	key    bool     // the step that gives the check its name; without any, all do
	same   int      // the whole screen must equal the one after step same-1; 0 means no such check
	last   string   // the only character left was deleted: the input must not begin with it any more
}

// Kind is a way of typing. The same steps run with ASCII letters first; what
// already fails there is not judged.
type kind struct {
	name  string
	about string
	steps func(u []string) []step
	needs func(*session) string // a reason why the program cannot be tested this way
}

const (
	left   = "\x1b[D"
	right  = "\x1b[C"
	del    = "\x1b[3~"
	back   = "\x7f"
	ctrlW  = "\x17"
	pasteA = "\x1b[200~"
	pasteB = "\x1b[201~"
)

func join(u []string) string { return strings.Join(u, "") }

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
}

var kinds = []kind{
	{name: "type", about: "type one character at a time", steps: func(u []string) (s []step) {
		for i := range u {
			t := join(u[:i+1])
			s = append(s, step{do: "typed " + t, send: u[i : i+1], text: t, before: t})
		}
		return
	}},
	{name: "commit", about: "send the whole text in one write, as an input method does", steps: func(u []string) []step {
		return []step{{do: "sent " + join(u) + " in one write", send: []string{join(u)}, text: join(u), before: join(u)}}
	}},
	{name: "split", about: "cut the bytes of a character in two, as a slow connection does", steps: func(u []string) []step {
		var c []string
		rest := ""
		for _, x := range u {
			n := (len(x) + 1) / 2
			if len(x) == 1 {
				n = 0
			}
			c, rest = append(c, rest+x[:n]), x[n:]
		}
		c = slices.DeleteFunc(append(c, rest), func(s string) bool { return s == "" })
		return []step{{do: "sent " + join(u) + " cut inside the characters", send: c, text: join(u), before: join(u)}}
	}},
	{name: "rewrite", about: "rewrite a syllable with Backspace and new text in one write", steps: func(u []string) (s []step) {
		for i := range u {
			t := join(u[:i+1])
			s = append(s, step{do: "typed " + t + " the way mobile keyboards do", send: stages(u[i]), text: t, before: t})
		}
		return
	}},
	{name: "paste", about: "paste (bracketed)", needs: func(s *session) string {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.term.BracketedPaste {
			return "the program does not ask for bracketed paste"
		}
		return ""
	}, steps: func(u []string) []step {
		return []step{{do: "pasted " + join(u), send: []string{pasteA + join(u) + pasteB}, text: join(u), before: join(u)}}
	}},
	{name: "backspace", about: "Backspace removes one whole character and leaves nothing behind", steps: func(u []string) (s []step) {
		for i := range u {
			t := join(u[:i+1])
			s = append(s, step{do: "typed " + t, send: u[i : i+1], text: t, before: t})
		}
		for i := len(u) - 1; i >= 0; i-- {
			t := join(u[:i])
			s = append(s, step{do: "typed " + join(u) + ", pressed Backspace " + times(len(u)-i), send: []string{back}, text: t, before: t, same: i, key: true})
		}
		s[len(s)-1].last = u[0]
		return
	}},
	{name: "left", about: "Left and Right move the cursor by one whole character", steps: func(u []string) []step {
		s := []step{{do: "typed " + join(u), send: []string{join(u)}, text: join(u), before: join(u)}}
		for i := len(u) - 1; i >= 0; i-- {
			s = append(s, step{do: "typed " + join(u) + ", pressed Left " + times(len(u)-i), send: []string{left}, text: join(u), before: join(u[:i]), key: true})
		}
		for i := range u {
			s = append(s, step{do: "typed " + join(u) + ", moved to the start, pressed Right " + times(i+1), send: []string{right}, text: join(u), before: join(u[:i+1]), key: true})
		}
		return s
	}},
	{name: "insert", about: "type in the middle of the text", steps: func(u []string) []step {
		n := len(u) - 1
		a, b := join(u[:n]), u[n]
		return []step{
			{do: "typed " + join(u), send: []string{join(u)}, text: join(u), before: join(u)},
			{do: "typed " + join(u) + ", pressed Left once", send: []string{left}, text: join(u), before: a},
			{do: "typed " + join(u) + ", pressed Left, typed x", send: []string{"x"}, text: a + "x" + b, before: a + "x", key: true},
			{do: "typed " + join(u) + ", pressed Left, typed x, pressed Backspace", send: []string{back}, text: join(u), before: a, same: 2},
		}
	}},
	{name: "delete", about: "Delete removes one whole character", steps: func(u []string) []step {
		var l []string
		for range u[1:] {
			l = append(l, left)
		}
		rest := join(u[1:])
		return []step{
			{do: "typed " + rest, send: []string{rest}, text: rest, before: rest},
			{do: "typed " + rest + ", moved to the start", send: l, text: rest, before: ""},
			{do: "typed " + rest + ", moved to the start, typed " + u[0], send: u[:1], text: join(u), before: u[0]},
			{do: "typed " + rest + ", moved to the start, typed " + u[0] + ", pressed Left", send: []string{left}, text: join(u), before: ""},
			{do: "typed " + rest + ", moved to the start, typed " + u[0] + ", pressed Left, pressed Delete", send: []string{del}, text: rest, before: "", same: 2, key: true},
		}
	}},
	{name: "word", about: "Ctrl-W removes the last word, not part of a character", steps: func(u []string) []step {
		i := slices.Index(u, " ") + 1
		first := join(u[:i])
		return []step{
			{do: "typed " + first, send: []string{first}, text: strings.TrimRight(first, " "), before: first},
			{do: "typed " + join(u), send: []string{join(u[i:])}, text: join(u), before: join(u)},
			{do: "typed " + join(u) + ", pressed Ctrl-W", send: []string{ctrlW}, text: strings.TrimRight(first, " "), before: first, gone: join(u[i:]), same: 1, key: true},
		}
	}},
	{name: "edge", about: "type past the right edge, then delete back"}, // see edge.go
}

// stages of typing one Hangul syllable: ㅎ, then Backspace and 하, then Backspace
// and 한. Any other character replaces itself twice, for the ASCII control.
func stages(c string) []string {
	r := []rune(c)[0]
	if r < 0xac00 || r > 0xd7a3 {
		return []string{"p", back + "q", back + c}
	}
	n := r - 0xac00
	out := []string{string([]rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")[n/588]), back + string(r-n%28)}
	if n%28 != 0 {
		out = append(out, back+c)
	}
	return out
}

func kindOf(name string) *kind {
	for i := range kinds {
		if kinds[i].name == name {
			return &kinds[i]
		}
	}
	return nil
}

// ascii gives the control text: as many characters in the same shape. ASCII
// letters stay, Ａ becomes A, and the other characters become small letters.
func ascii(u []string) []string {
	out := make([]string, len(u))
	n := 0
	for i, c := range u {
		if c == " " {
			out[i] = " "
			continue
		}
		if r := []rune(norm.NFKC.String(c)); len(r) == 1 && r[0] < 0x80 && (unicode.IsLetter(r[0]) || unicode.IsDigit(r[0])) {
			out[i] = string(r)
			continue
		}
		for {
			out[i] = string(rune('a' + n%23)) // never x, y or z: they are typed as markers
			if n++; n > 23 || !slices.Contains(out[:i], out[i]) && !slices.Contains(u, out[i]) {
				break
			}
		}
	}
	return out
}

// long is a control text with as many letters as the text has bytes: some
// programs treat long text differently.
func long(u []string) []string {
	var out []string
	for i, c := range u {
		for range len(c) {
			if c == " " {
				out = append(out, c)
			} else {
				out = append(out, string(rune('a'+(i*7+len(out))%23)))
			}
		}
	}
	return out
}

// caret says how the program shows where the next character goes. Many draw
// their own cursor as an inverse cell and hide the real one, which then stays
// one column to the right, or somewhere else.
type caret struct {
	real  bool // the terminal cursor is there, or beside it
	off   int  // -1, 0 or 1: which side of the character
	drawn bool // an inverse cell is there
}

func (c caret) none() bool  { return !c.real && !c.drawn }
func (c caret) exact() bool { return c.real && c.off == 0 }

// matches reports whether the caret seen now is as good as the control's.
func (c caret) matches(control caret) bool {
	switch {
	case control.none() || c.exact():
		return true
	case control.exact():
		return false
	}
	return control.drawn && c.drawn || control.real && c.real && c.off == control.off
}

func caretAt(sn snapshot, x, y int) caret {
	c := caret{drawn: drawnAt(sn, x, y)}
	if sn.y != y {
		return c
	}
	under, before := 1, 1 // widths of the characters on both sides
	if x < len(sn.cells[y]) {
		under = max(1, sn.cells[y][x].W)
	}
	if x > 1 && x <= len(sn.cells[y]) && sn.cells[y][x-1].W == 0 {
		before = 2
	}
	switch d := sn.x - x; {
	case d == 0:
		c.real = true
	case sn.hidden && !c.drawn: // it may mean nothing: the program draws a cursor in a way we do not know
	case d == 1 || d == under:
		c.real, c.off = true, 1
	case d == -1 || d == -before:
		c.real, c.off = true, -1
	}
	return c
}

// result of one step
type outcome struct {
	snap        snapshot
	textOK      bool
	seen        bool // the text left of the caret is there, so the caret has a place
	caret       caret
	caretOK     bool
	sameOK      bool
	late        int // milliseconds the screen was wrong before it repaired itself
	wantX, gotX int
	y, gotY     int // y: the row of the input
	died        string
}

// place is where the caret belongs after the given text.
func (s *session) place(before string) (x, y int) {
	return s.x0 + s.width(before), s.y0
}

// row finds the input when a list that opened above it has moved it: a row with
// the same prompt that shows the text and has the cursor.
func (s *session) row(sn snapshot, st step) int {
	x := s.x0 + s.width(st.before)
	if sn.shows(st.text, s.x0, s.y0) {
		return s.y0
	}
	for y := range sn.cells {
		if y != s.y0 && rowText(sn.cells[y][:s.x0]) == s.prompt && sn.shows(st.text, s.x0, y) && !caretAt(sn, x, y).none() {
			return y
		}
	}
	return s.y0
}

func drawnAt(sn snapshot, x, y int) bool {
	if x < 0 || x >= len(sn.cells[y]) || !sn.cells[y][x].Inverse {
		return false
	}
	return x == 0 || !sn.cells[y][x-1].Inverse // the start of the inverse part
}

// run performs the steps. control holds the outcomes of the ASCII run, or nil
// when this is the ASCII run; what failed there is neither awaited nor judged.
// usual is the caret the program showed for the first ASCII text. The run ends
// at the first problem.
func (s *session) run(steps []step, control []outcome, usual caret) []outcome {
	var out []outcome
	for i, st := range steps {
		wx, _ := s.place(st.before)
		o := outcome{wantX: wx}
		var typed []string
		for _, x := range steps[:i+1] {
			typed = append(typed, term.Clusters(x.text)...)
		}
		eval := func(sn snapshot) (textOK, sameOK, caretOK bool, c caret) {
			o.y = s.row(sn, st)
			o.seen = sn.begins(st.before, s.x0, o.y)
			textOK = sn.shows(st.text, s.x0, o.y) && (st.gone == "" || !strings.Contains(sn.plain(s.x0, o.y), st.gone))
			if st.last != "" { // a placeholder may be back
				textOK = !sn.begins(st.last, s.x0, o.y) && !sn.begins(string(utf8.RuneError), s.x0, o.y)
			}
			sameOK = st.same == 0 || s.restored(sn, out[st.same-1].snap, typed)
			c = caretAt(sn, wx, o.y)
			if control == nil {
				// Beside its usual place, the cursor of the last step can look right for
				// this one before the program has moved it.
				return textOK, sameOK, c.matches(usual) && (usual.none() || c.exact() == usual.exact() || c.drawn), c
			}
			k := control[i]
			return textOK || !k.textOK, sameOK || !k.sameOK, c.matches(k.caret) || !k.seen || !o.seen, c
		}
		s.send(st.send...)
		good := func(sn snapshot) bool {
			t, same, c, _ := eval(sn)
			return t && same && c
		}
		sn, _, late := s.await(good, s.patience)
		if _, same, _, _ := eval(sn); !same && len(s.restless) == 0 && !s.dead() {
			if s.watch(); len(s.restless) > 0 {
				sn, _, late = s.await(good, s.patience)
			}
		}
		o.snap, o.late = sn, int(late.Milliseconds())
		o.textOK, o.sameOK, o.caretOK, o.caret = eval(sn)
		o.gotX, o.gotY = sn.x, sn.y
		if s.dead() {
			o.died = s.exit
		}
		out = append(out, o)
		if o.died != "" || control != nil && !(o.textOK && o.sameOK && o.caretOK) {
			break
		}
	}
	return out
}
