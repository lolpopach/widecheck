package term

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

type shown struct {
	Rows []string
	X, Y int
}

// Short sequences on a 10x4 screen, with what xterm.js 6.0.0 shows for them,
// and tmux 3.6b where it shows something else.
func TestSequences(t *testing.T) {
	b, err := os.ReadFile("testdata/sequences.json")
	if err != nil {
		t.Fatal(err)
	}
	var all []struct {
		Name string
		Raw  []byte
		shown
		Tmux *shown
	}
	if err := json.Unmarshal(b, &all); err != nil || len(all) < 40 {
		t.Fatal(len(all), err)
	}
	// Known differences, on purpose.
	notXterm := []string{ // xterm.js gives a mark its own column here, and drops broken bytes
		"mark after restore", "mark after restore, then text", "mark after a cursor move", "mark after CR",
		"mark after SGR", "mark after backspace", "mark at the start", "raw C1 bytes",
	}
	notTmux := []string{ // tmux keeps or moves half a character, and keeps control characters in its cells
		"insert mode pushes wide off", "delete half of wide", "insert into wide", "erase over half of wide", "C1 controls", "C1 next line",
	}
	for _, c := range all {
		for _, tmux := range []bool{false, true} {
			want, known := c.shown, notXterm
			if tmux {
				known = notTmux
				if c.Tmux != nil {
					want = *c.Tmux
				}
			}
			tm := New(10, 4, CodePoint)
			tm.Tmux = tmux
			tm.Write(c.Raw)
			x, y := tm.Cursor()
			same := slices.Equal(rowsOf(tm), want.Rows) && x == want.X && y == want.Y
			if same == slices.Contains(known, c.Name) {
				t.Errorf("%s (%q), tmux %v:\n got %q cursor %d,%d\nwant %q cursor %d,%d", c.Name, c.Raw, tmux, rowsOf(tm), x, y, want.Rows, want.X, want.Y)
			}
		}
	}
}
