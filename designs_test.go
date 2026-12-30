package main

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"

	"github.com/lolpopach/widecheck/internal/term"
)

// design is a correct line editor that looks unusual. widecheck must not blame
// any of them. draw paints the whole screen; accept gives what a typed character
// adds to the text.
type design struct {
	draw   func(left, right string) string
	accept func(text string, r rune) string
	paste  func(text string) string     // what a paste adds to the text
	back   func(left []string) []string // what Backspace leaves
	step   func(left []string) int      // how many characters one Left passes
	tick   time.Duration                // repaint this often without any key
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
	"many bytes": {draw: plainDraw, accept: func(text string, r rune) string {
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
	"cursor stays in a full row": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 78, false)
		if left != "" && cx == 0 && right == "" {
			cx, cy, rows = 77, cy-1, rows[:len(rows)-1]
		}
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

// changes are correct editors that change the text or move the cursor on
// purpose. That is theirs to decide, so it may be noted but never be a failure.
var changes = map[string]design{
	"rows after an arrow": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 46, false)
		if cy > 0 {
			cx++
		}
		return "> " + strings.Join(rows, "\r\n  ›") + at(cy, 2+cx)
	}},
	"paste becomes a word": {draw: plainDraw, paste: func(string) string { return "[pasted]" }},
	"lower case":           {draw: plainDraw, accept: func(_ string, r rune) string { return strings.ToLower(string(r)) }},
	"long paste becomes a line count": {draw: plainDraw, paste: func(s string) string {
		if len(s) > 10 {
			return "[pasted 1 line]"
		}
		return s
	}},
	"dim suggestion":         {draw: suggest("2")},
	"Backspace takes a part": {draw: plainDraw, back: takesPart},

	"grey suggestion":       {draw: suggest("38;5;240")},
	"suggestion like text":  {draw: suggest("0")},
	"dots for wide letters": {draw: func(left, right string) string { return plainDraw(dots(left), dots(right)) }},
	"code points spelled out": {draw: plainDraw, accept: func(_ string, r rune) string {
		if r > 0x2e80 {
			return fmt.Sprintf("<%X>", r)
		}
		return string(r)
	}},
	"space between scripts": {draw: plainDraw, accept: func(text string, r rune) string {
		if text != "" && hasWide(text[len(text)-1:]) != hasWide(string(r)) && !strings.HasSuffix(text, " ") {
			return " " + string(r)
		}
		return string(r)
	}},
	"decomposed on the screen": {draw: func(left, right string) string {
		return "> " + norm.NFD.String(left+right) + at(0, 2+cols(left))
	}},
	"Left passes a word": {draw: plainDraw, step: func(left []string) int {
		if hasWide(strings.Join(left, "")) {
			return len(left)
		}
		return 1
	}},
	"Left passes two letters": {draw: plainDraw, step: func(left []string) int {
		if hasWide(strings.Join(left, "")) {
			return min(2, len(left))
		}
		return 1
	}},
	"last deleted below": {draw: func(left, right string) string {
		s, all := plainDraw(left, right), last.left+last.right
		if strings.HasPrefix(all, left+right) && hasWide(all) && all != left+right {
			last.note = all
		}
		last.left, last.right = left, right
		return "\x1b[3;1Hlast deleted: " + last.note + "\x1b[H" + s
	}},
	"reading beside the text": {draw: func(left, right string) string {
		s := fill("> "+left+right, 60)
		if hasWide(left + right) {
			s += "read: " + left[:min(len(left), 9)/3*3]
		}
		return s + at(0, 2+cols(left))
	}},
	"two letters stay together": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 70, false)
		if n := len(rows) - 1; n > 0 && hasWide(rows[n]) && right == "" && cy == n {
			u := term.Clusters(rows[n-1])
			rows[n-1], rows[n] = strings.Join(u[:len(u)-1], ""), u[len(u)-1]+rows[n]
			cx += cols(u[len(u)-1])
		}
		return "> " + strings.Join(rows, "\r\n  ") + at(cy, 2+cx)
	}},

	"only ASCII is accepted": {draw: plainDraw, accept: func(_ string, r rune) string {
		if r > 0x7f {
			return ""
		}
		return string(r)
	}},
	"Latin becomes wide": {draw: plainDraw, accept: func(text string, r rune) string {
		if hasWide(text) && r > ' ' && r < 0x7f {
			return width.Widen.String(string(r))
		}
		return string(r)
	}},
	"Backspace removes a word": {draw: plainDraw, back: func(left []string) []string {
		n := len(left) - 1
		for hasWide(left[n]) && n > 0 && left[n-1] != " " {
			n--
		}
		return left[:n]
	}},
	"corner brackets around": {draw: func(left, right string) string {
		if !hasWide(left + right) {
			return plainDraw(left, right)
		}
		return plainDraw("「"+left, right+"」")
	}},
	"prompt names the language": {draw: func(left, right string) string {
		if !hasWide(left + right) {
			return plainDraw(left, right)
		}
		rows, cx, cy := layout(left, right, 70, false)
		return "[wide] > " + strings.Join(rows, "\r\n         ") + at(cy, 9+cx)
	}},
	"converted at the next key": {draw: plainDraw, accept: func(text string, r rune) string {
		if hasWide(string(r)) && len([]rune(text))%3 == 2 {
			return "漢" + string(r)
		}
		return string(r)
	}},
	"scrolls by half a screen": {draw: func(left, right string) string {
		for cols(left) > 70 {
			left = strings.Join(term.Clusters(left)[len(term.Clusters(left))/2:], "")
		}
		for cols(left+right) > 76 {
			u := term.Clusters(right)
			right = strings.Join(u[:len(u)-1], "")
		}
		return "> " + left + right + at(0, 2+cols(left))
	}},
	"numbered rows": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 60, false)
		s := ""
		for i, r := range rows {
			s += fmt.Sprintf("%2d ", i+1) + r + "\r\n"
		}
		return s + at(cy, 3+cx)
	}},
	"first Backspace selects": {draw: func(left, right string) string {
		if u := term.Clusters(left); last.note != "" && len(u) > 0 {
			c := u[len(u)-1]
			l := strings.TrimSuffix(left, c)
			return "> " + l + "\x1b[7m" + c + "\x1b[0m" + right + at(0, 2+cols(l))
		}
		return plainDraw(left, right)
	}, back: func(left []string) []string {
		if last.note == "" && hasWide(left[len(left)-1]) {
			last.note = "selected"
			return left
		}
		last.note = ""
		return left[:len(left)-1]
	}},
	"echo in the title row": {draw: func(left, right string) string {
		if hasWide(left + right) {
			return at(20, 0) + "> " + left + right + at(0, 0) + plainDraw(left, right)
		}
		return plainDraw(left, right)
	}},
}

func dots(s string) string {
	return strings.Map(func(r rune) rune {
		if r > 0x2e80 {
			return '·'
		}
		return r
	}, s)
}

// suggest completes the text from a history, in the given style.
func suggest(style string) func(left, right string) string {
	return func(left, right string) string {
		s := plainDraw(left, right)
		for _, h := range []string{"한국어를 배우자", "로그인해줘", "고맙습니다만", "안녕하세요 여러분", "다시 해줘요", "테스트 실행하기", "수정해줘요", "ＡＢＣ１２３４", "報告", "报错了，怎么办？好"} {
			if t, ok := strings.CutPrefix(h, left); ok && left != "" && right == "" {
				return s[:len("> "+left)] + "\x1b[" + style + "m" + t + "\x1b[0m" + at(0, 2+cols(left))
			}
		}
		return s
	}
}

// takesPart is the Backspace of an input method: 닭 becomes 달, then 다, then ㄷ.
func takesPart(left []string) []string {
	n := len(left) - 1
	r := []rune(left[n])[0]
	switch i := r - 0xac00; {
	case i < 0 || i >= 11172:
		return left[:n]
	case i%28 != 0:
		return append(left[:n:n], string(r-i%28))
	default:
		return append(left[:n:n], string([]rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")[i/588]))
	}
}

func plainDraw(left, right string) string {
	rows, cx, cy := layout(left, right, 78, false)
	return "> " + strings.Join(rows, "\r\n  ") + at(cy, 2+cx)
}

// mistakes are wrong on purpose. Each one runs in a process of its own, so what
// they remember of the last screen is in one variable.
var last struct {
	left, right string
	col         int
	note        string
}

var mistakes = map[string]design{
	"leaves the last letter": {draw: func(left, right string) string {
		s := plainDraw(left, right)
		if old := last.left + last.right; len(old) > len(left+right) && hasWide(old) && right != "" {
			u := term.Clusters(old)
			c := u[len(u)-1]
			s = "> " + left + right + at(0, 2+cols(old)-cols(c)) + c + at(0, 2+cols(left))
		}
		last.left, last.right = left, right
		return s
	}},
	"erases one column": {draw: func(left, right string) string {
		s := plainDraw(left, right)
		if old := last.left; right == "" && len(old) > len(left) && hasWide(old) {
			s = plainDraw(old, "") + "\b \b"
		}
		last.left = left
		return s
	}},
	"cuts UTF-16 pairs": {draw: plainDraw, back: func(left []string) []string {
		n := len(left) - 1
		if []rune(left[n])[0] > 0xffff {
			return append(left[:n:n], "\ufffd")
		}
		return left[:n]
	}},
	"repeats its first row": {draw: func(left, right string) string {
		rows, cx, cy := layout(left, right, 78, false)
		again := ""
		if len(left) < len(last.left) && hasWide(left) && len(rows) > 1 {
			again, cy = "> "+rows[0]+"\r\n", cy+1
		}
		last.left = left
		return again + "> " + strings.Join(rows, "\r\n  ") + at(cy, 2+cx)
	}},
	"counts letters at the edge": {draw: func(left, right string) string {
		n := 2 + len([]rune(left+right))
		return "> " + left + right + at(n/80, n%80)
	}},
	"forgets the empty column": {draw: func(left, right string) string {
		w := 2 + cols(left)
		return "> " + left + right + at(w/80, w%80)
	}},
	"lands inside a character": {draw: func(left, right string) string {
		col := cols(left)
		if right != "" && hasWide(right) {
			col = max(0, cols(left+right)-3*len([]rune(right)))
		}
		return "> " + left + right + at(0, 2+col)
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
