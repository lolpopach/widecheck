package term

import (
	"unicode"

	"github.com/rivo/uniseg"
	"golang.org/x/text/width"
)

// Model is one of the two ways real terminals decide how many columns a
// character takes. They agree on Hangul syllables, kana and Chinese characters
// and disagree on joined emoji and variation selectors.
type Model int

const (
	// CodePoint adds up the width of every code point, like wcwidth(3).
	CodePoint Model = iota
	// Cluster gives one width to a whole grapheme cluster (UAX #29), as
	// terminals with mode 2027 do.
	Cluster
)

func (m Model) String() string {
	return [...]string{"code point", "grapheme cluster"}[m]
}

// RuneWidth is the number of columns of a single code point: 0, 1 or 2.
// Wide and fullwidth (UAX #11) take two; ambiguous characters take one.
func RuneWidth(r rune) int {
	switch {
	case r < 0x20 || r == 0x7f:
		return 0
	case r < 0x300:
		return 1
	case r >= 0x1160 && r <= 0x11ff, r >= 0xd7b0 && r <= 0xd7ff: // vowels and finals of decomposed Hangul
		return 0
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1f3fb && r <= 0x1f3ff:
		return 2
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// Width is the number of columns of a string under the model.
func (m Model) Width(s string) int {
	n := 0
	if m == Cluster {
		for _, c := range Clusters(s) {
			n += clusterWidth(c)
		}
		return n
	}
	for _, r := range s {
		n += RuneWidth(r)
	}
	return n
}

// Clusters splits a string into grapheme clusters (UAX #29).
func Clusters(s string) []string {
	var out []string
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		out = append(out, g.Str())
	}
	return out
}

func clusterWidth(c string) int {
	w, flags := 0, 0
	for _, r := range c {
		if r == 0xfe0f { // emoji presentation
			w = 2
			continue
		}
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			flags++
		}
		w = max(w, RuneWidth(r))
	}
	if flags >= 2 {
		return 2
	}
	return min(w, 2)
}
