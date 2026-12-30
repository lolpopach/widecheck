package main

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/text/width"

	"github.com/lolpopach/widecheck/internal/term"
)

// design is a correct line editor that looks unusual. widecheck must not blame
// any of them. draw paints the whole screen; accept gives what a typed character
// adds to the text.
type design struct {
	draw   func(left, right string) string
	accept func(text string, r rune) string
	tick   time.Duration // repaint this often without any key
}

func cols(s string) int { return term.Cluster.Width(s) }

func fill(s string, n int) string { return s + strings.Repeat(" ", max(0, n-cols(s))) }

func at(row, col int) string { return fmt.Sprintf("\x1b[%d;%dH", row+1, col+1) }

// layout breaks the text into rows. A caret behind a full row waits at the
// start of the next one. With strict, a row never starts with 。
func layout(left, right string, room int, strict bool) (rows []string, cx, cy int) {
	row := ""
	for i, c := range append(term.Clusters(left), term.Clusters(right)...) {
		if cols(row+c) > room {
			next := ""
			if u := term.Clusters(row); strict && c == "。" {
				row, next = strings.Join(u[:len(u)-1], ""), u[len(u)-1]
			}
			rows, row = append(rows, row), next
		}
		row += c
		if i == len(term.Clusters(left))-1 {
			cx, cy = cols(row), len(rows)
		}
	}
	rows = append(rows, row)
	if cx == room {
		cx, cy = 0, cy+1
		if cy == len(rows) {
			rows = append(rows, "")
		}
	}
	return
}

// under splits the text right of the caret into the character under it and the rest.
func under(right string) (string, string) {
	if right == "" {
		return " ", ""
	}
	c := term.Clusters(right)[0]
	return c, right[len(c):]
}

func hasWide(s string) bool { return len(s) != len([]rune(s)) }

var designs = map[string]design{
	"menu above": {draw: func(left, right string) string {
		s, y := "", 0
		if strings.HasPrefix(left+right, "/") {
			s, y = "│ /help\r\n│ /model\r\n│ /quit\r\n", 3
		}
		return s + "│ " + left + right + at(y, 2+cols(left))
	}},
	"brackets": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 50, false)
		s := ""
		for _, r := range rows {
			s += "[ " + fill(r, 50) + " ]\r\n"
		}
		return s + at(cy, 2+cx)
	}},
	"indented rows": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 46, false)
		s := "> " + strings.Join(rows, "\r\n    ")
		if cy > 0 {
			cx += 2
		}
		return s + at(cy, 2+cx)
	}},
	"coloured caret": {draw: func(left, right string) string {
		c, rest := under(right)
		return "\x1b[?25l> " + left + "\x1b[47;30m" + c + "\x1b[0m" + rest + at(0, 2+cols(left+c))
	}},
	"inverse caret": {draw: func(left, right string) string { // slow enough to see its cursor of the last step
		time.Sleep(60 * time.Millisecond)
		c, rest := under(right)
		return "\x1b[?25l> " + left + "\x1b[7m" + c + "\x1b[0m" + rest + at(0, 3+cols(left))
	}},
	"coloured caret in a coloured box": {draw: func(left, right string) string {
		c, rest := under(right)
		return "\x1b[?25l \x1b[48;5;236m> " + left + "\x1b[48;5;250m" + c + "\x1b[48;5;236m" + fill(rest, 60) + "\x1b[0m" + at(0, 3+cols(left+c))
	}},
	"underlined caret": {draw: func(left, right string) string { // the hidden cursor stays behind the text
		c, rest := under(right)
		return "\x1b[?25l> " + left + "\x1b[4m" + c + "\x1b[0m" + rest + at(0, 2+cols(left+right))
	}},
	"caret beside the cursor": {draw: func(left, right string) string { // visible, on the far side of the character
		c, rest := under(right)
		return "> " + left + "\x1b[1m" + c + "\x1b[0m" + rest + at(0, 2+cols(left+c))
	}},
	"inverse box": {draw: func(left, right string) string {
		return "Name\r\n\x1b[7m " + fill(left+right, 60) + "\x1b[0m" + at(1, 1+cols(left))
	}},
	"twelve bytes": {draw: plainDraw, accept: func(text string, r rune) string {
		if len(text)+len(string(r)) > 12 {
			return ""
		}
		return string(r)
	}},
	"many bytes": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 78, false)
		return "> " + strings.Join(rows, "\r\n  ") + at(cy, 2+cx)
	}, accept: func(text string, r rune) string {
		if len(text)+len(string(r)) > 128 {
			return ""
		}
		return string(r)
	}},
	"matches above": {draw: func(left, right string) string {
		s, y := "", 0
		if hasWide(left + right) {
			s, y = "  one match\r\n  another match\r\n", 2
		}
		return s + "> " + left + right + at(y, 2+cols(left))
	}},
	"narrow letters": {draw: plainDraw, accept: func(_ string, r rune) string { return width.Fold.String(string(r)) }},
	"clock": {tick: 200 * time.Millisecond, draw: func(left, right string) string {
		return time.Now().Format("15:04:05.0") + "\r\n> " + left + right + at(1, 2+cols(left))
	}},
	"clock beside the text": {tick: 200 * time.Millisecond, draw: func(left, right string) string {
		return fill("> "+left+right, 60) + time.Now().Format("15:04:05.0") + at(0, 2+cols(left))
	}},
	"field that scrolls": {draw: func(left, right string) string {
		room, cut := 36, ""
		for cols(left) > room {
			c := term.Clusters(left)[0]
			left, cut = left[len(c):], "<"
		}
		shown := left
		for _, c := range term.Clusters(right) {
			if cols(shown+c) > room {
				break
			}
			shown += c
		}
		return fill(cut, 1) + "[" + fill(shown, room+1) + "]" + at(0, 2+cols(left))
	}},
	"no 。 at the start of a row": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 60, true)
		return "> " + strings.Join(rows, "\r\n  ") + at(cy, 2+cx)
	}},
	"counter": {draw: func(left, right string) string {
		return fill("> "+left+right, 64) + fmt.Sprint(len([]rune(left+right)), " letters") + at(0, 2+cols(left))
	}},
	"centred": {draw: func(left, right string) string {
		x := (80 - cols(left+right)) / 2
		return "Name\r\n" + strings.Repeat(" ", x) + left + right + at(1, x+cols(left))
	}},
}

func plainDraw(left, right string) string { return "> " + left + right + at(0, 2+cols(left)) }

// mistakes are wrong on purpose. Each one runs in a process of its own, so what
// they remember of the last screen is in one variable.
var last struct {
	left, right string
	col         int
}

var mistakes = map[string]design{
	"leaves the last letter": {draw: func(left, right string) string {
		s := plainDraw(left, right)
		if old := last.left + last.right; len(old) > len(left+right) && hasWide(old) && right != "" {
			u := term.Clusters(old)
			s = "> " + left + right + " " + u[len(u)-1] + at(0, 2+cols(left))
		}
		last.left, last.right = left, right
		return s
	}},
	"steps right by one": {draw: func(left, right string) string {
		col := cols(left)
		if left+right == last.left+last.right && len(left) > len(last.left) {
			col = last.col + 1
		}
		last.left, last.right, last.col = left, right, col
		return "> " + left + right + at(0, 2+col)
	}},
}
