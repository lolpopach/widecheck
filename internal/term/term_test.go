package term

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

type stream struct {
	Name             string
	Cols, Rows, X, Y int
	Raw              []byte
	Cells            []string
}

func text(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		b.WriteString(c.S)
	}
	return strings.TrimRight(b.String(), " ")
}

// Real programs' output must look the same here and in xterm.js 6.0.0.
func TestSameAsXterm(t *testing.T) {
	f, err := os.Open("testdata/xterm.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var all []stream
	if err := json.NewDecoder(z).Decode(&all); err != nil || len(all) < 100 {
		t.Fatal(len(all), err)
	}
	// xterm.js gives a Hangul vowel its own column when a colour or cursor
	// sequence separates it from its consonant. tmux 3.6 joins them, and so do we.
	loose := regexp.MustCompile("[a-zA-Z\b][\u1160-\u11ff]")
	skipped := 0
	for i, s := range all {
		if loose.Match(s.Raw) {
			skipped++
			continue
		}
		tm := New(s.Cols, s.Rows, CodePoint)
		tm.Write(s.Raw)
		for y, row := range tm.Grid() {
			if got := text(row); got != s.Cells[y] {
				t.Errorf("%d %s row %d\n got %q\nwant %q", i, s.Name, y, got, s.Cells[y])
				break
			}
		}
		if x, y := tm.Cursor(); x != s.X || y != s.Y {
			t.Errorf("%d %s cursor %d,%d want %d,%d", i, s.Name, x, y, s.X, s.Y)
		}
	}
	t.Logf("%d streams compared, %d skipped", len(all)-skipped, skipped)
}

func TestKeepCut(t *testing.T) {
	tm := New(10, 2, CodePoint)
	tm.KeepCut = true
	tm.Write([]byte("한a\x1b[2G\x1b[K"))
	if got := text(tm.Grid()[0]); got != "한" {
		t.Errorf("got %q", got)
	}
}

func TestScreen(t *testing.T) {
	for _, c := range []struct {
		name, in, want string
		x, y           int
		m              Model
	}{
		{"wide", "한a", "한a", 3, 0, 0},
		{"wide at the edge wraps whole", "123456789한", "123456789|한", 2, 1, 0},
		{"pending wrap", "1234567890", "1234567890", 10, 0, 0},
		{"overwrite left half", "한\rx", "x", 1, 0, 0},
		{"overwrite right half", "한\x1b[2Gx", " x", 2, 0, 0},
		{"erase right half", "한\x1b[2G\x1b[K", "", 1, 0, 0},
		{"insert before wide", "한\r\x1b[@", " 한", 0, 0, 0},
		{"delete half", "한a\r\x1b[P", " a", 0, 0, 0},
		{"combining", "e\u0301x", "e\u0301x", 2, 0, 0},
		{"decomposed Hangul", "\u1112\u1161\u11ab", "\u1112\u1161\u11ab", 2, 0, 0},
		{"halfwidth kana", "ｶﾞ", "ｶﾞ", 2, 0, 0},
		{"ambiguous is one column", "①─", "①─", 2, 0, 0},
		{"joined emoji, per code point", "👩\u200d💻", "👩\u200d💻", 4, 0, CodePoint},
		{"joined emoji, per cluster", "👩\u200d💻", "👩\u200d💻", 2, 0, Cluster},
		{"variation selector, per code point", "❤\ufe0fa", "❤\ufe0fa", 2, 0, CodePoint},
		{"variation selector, per cluster", "❤\ufe0fa", "❤\ufe0fa", 3, 0, Cluster},
		{"flag, per cluster", "🇰🇷", "🇰🇷", 2, 0, Cluster},
		{"alternate screen", "a\x1b[?1049hb\x1b[?1049l", "a", 1, 0, 0},
		{"scroll region", "\x1b[1;2ra\r\nb\r\nc", "b|c", 1, 1, 0},
		{"colour number 7 is not inverse", "\x1b[38;5;7ma", "a", 1, 0, 0},
		{"broken UTF-8", "\xed\x95x", "\ufffdx", 2, 0, 0},
		{"unfinished sequence", "a\x1b[12", "a", 1, 0, 0},
		{"line drawing", "\x1b(0q\x1b(B", "─", 1, 0, 0},
		{"huge numbers", "\x1b[99999999999999999999Ca\x1b[999999999S", "", 10, 0, 0},
	} {
		tm := New(10, 4, c.m)
		tm.Write([]byte(c.in))
		var rows []string
		for _, r := range tm.Grid() {
			rows = append(rows, text(r))
		}
		if got := strings.TrimRight(strings.Join(rows, "|"), "|"); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
		if x, y := tm.Cursor(); x != c.x || y != c.y {
			t.Errorf("%s: cursor %d,%d want %d,%d", c.name, x, y, c.x, c.y)
		}
	}
}

// Whatever a program prints, the emulator must not crash or break its grid.
func FuzzWrite(f *testing.F) {
	for _, s := range []string{"한\x1b[2G\x1b[K", "\x1b[5;2r\x1b[L\x1b[M", "\x1b[?1049h\x1b[4h한글\x1b[3P", "👩\u200d💻\x1b[b", "\x1b]11;?\x07\x1bP\x1b\\"} {
		f.Add([]byte(s), true)
	}
	f.Fuzz(func(t *testing.T, b []byte, cluster bool) {
		m := CodePoint
		if cluster {
			m = Cluster
		}
		tm := New(7, 3, m)
		tm.Write(b)
		x, y := tm.Cursor()
		if x < 0 || x > 7 || y < 0 || y >= 3 {
			t.Fatal("cursor outside", x, y)
		}
		for _, r := range tm.Grid() {
			if len(r) != 7 {
				t.Fatal("row length", len(r))
			}
			for x, c := range r {
				if c.W == 0 && (x == 0 || r[x-1].W != 2) || c.W == 2 && (x == 6 || r[x+1].W != 0) {
					t.Fatalf("half a character at %d in %+v", x, r)
				}
			}
		}
	})
}
