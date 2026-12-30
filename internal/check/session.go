package check

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/creack/pty"
	"golang.org/x/text/unicode/norm"

	"github.com/lolpopach/widecheck/internal/term"
)

// App says how to start a program and reach its text input.
type App struct {
	Command []string
	Dir     string
	Env     []string // nil means the environment of widecheck
	Cols    int
	Rows    int
	Before  string        // keys to press before typing
	Ready   string        // text that must be on screen before typing
	Start   time.Duration // how long the program may take to start
}

const (
	quiet    = 30 * time.Millisecond   // no output for this long before the screen is read
	patience = 1200 * time.Millisecond // a screen may stay wrong for this long before it is a problem
	confirm  = 3 * patience            // the same, when a problem is looked at again
	tooSlow  = confirm / 8             // a program that needs longer for a plain letter is not judged
)

type snapshot struct {
	cells  [][]term.Cell
	x, y   int
	hidden bool
}

type session struct {
	app  App
	cmd  *exec.Cmd
	pty  *os.File
	mu   sync.Mutex
	term *term.Term
	last time.Time // of the last output
	raw  []byte
	done chan struct{}
	exit string
	keys chan string // written by a goroutine: a program that stops reading must not stop us

	x0, y0   int          // where typed text appears
	prompt   string       // what is left of it
	style    string       // the colour of typed text
	restless map[int]bool // rows that change without any key: clocks, spinners
	patience time.Duration
	slowest  time.Duration // longest wait for a screen that then was right
}

var utf8Name = regexp.MustCompile(`(?i)utf-?8`)

// utf8Locale reports whether programs with this environment expect UTF-8.
func utf8Locale(env []string) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} { // the first one that is set counts
		value := ""
		for _, e := range env {
			if v, ok := strings.CutPrefix(e, name+"="); ok {
				value = v
			}
		}
		if value != "" {
			return utf8Name.MatchString(value)
		}
	}
	return false
}

// fallbackLocale is one that exists without installing anything.
func fallbackLocale(goos string) string {
	if goos == "darwin" {
		return "en_US.UTF-8"
	}
	return "C.UTF-8"
}

func start(app App, m term.Model) (*session, error) {
	s := &session{app: app, term: term.New(app.Cols, app.Rows, m), last: time.Now(), patience: patience, restless: map[int]bool{}, done: make(chan struct{}), keys: make(chan string, 4096)}
	s.term.Tmux = m == term.CodePoint
	s.cmd = exec.Command(app.Command[0], app.Command[1:]...)
	s.cmd.Dir = app.Dir
	env := app.Env
	if env == nil {
		env = os.Environ()
	}
	for _, e := range env {
		switch k, _, _ := strings.Cut(e, "="); k {
		case "TERM", "COLORTERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "TMUX", "TMUX_PANE", "COLUMNS", "LINES", "NO_COLOR":
		default:
			s.cmd.Env = append(s.cmd.Env, e)
		}
	}
	s.cmd.Env = append(s.cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor")
	if !utf8Locale(s.cmd.Env) {
		s.cmd.Env = append(s.cmd.Env, "LC_ALL="+fallbackLocale(runtime.GOOS))
	}
	f, err := live.start(s)
	if err != nil {
		return nil, fmt.Errorf("cannot start %s: %w", app.Command[0], err)
	}
	s.term.Reply = func(b []byte) { s.write(string(b)) }
	go func() {
		for {
			select {
			case k := <-s.keys:
				io.WriteString(f, k)
			case <-s.done:
				return
			}
		}
	}()
	go s.read()
	return s, nil
}

func (s *session) read() {
	buf := make([]byte, 64<<10)
	for {
		n, err := s.pty.Read(buf)
		s.mu.Lock()
		s.term.Write(buf[:n])
		s.last = time.Now()
		if len(s.raw) < 4<<20 {
			s.raw = append(s.raw, buf[:n]...)
		}
		s.mu.Unlock()
		if err != nil {
			break
		}
	}
	err := s.cmd.Wait()
	s.mu.Lock()
	s.exit = "exit status 0"
	if err != nil {
		s.exit = err.Error()
	}
	s.mu.Unlock()
	close(s.done)
}

func (s *session) write(k string) {
	select {
	case s.keys <- k:
	default: // the program has not read anything for thousands of keys
	}
}

func (s *session) dead() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// sessions are the programs that run now.
type sessions struct {
	mu      sync.Mutex
	all     map[*session]bool
	stopped bool
}

var live = sessions{all: map[*session]bool{}}

// start holds the lock, so that Stop misses no program that is just starting.
func (l *sessions) start(s *session) (*os.File, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil, errors.New("widecheck is stopping")
	}
	f, err := pty.StartWithSize(s.cmd, &pty.Winsize{Cols: uint16(s.app.Cols), Rows: uint16(s.app.Rows)})
	if err == nil {
		s.pty, l.all[s] = f, true
	}
	return f, err
}

// Stop ends every program that was started and lets no new one start.
func Stop() {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.stopped = true
	for s := range live.all {
		syscall.Kill(-s.cmd.Process.Pid, syscall.SIGHUP)
	}
	time.Sleep(100 * time.Millisecond)
	for s := range live.all {
		syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	}
}

func (s *session) close() {
	defer func() {
		live.mu.Lock()
		delete(live.all, s)
		live.mu.Unlock()
	}()
	pid := s.cmd.Process.Pid // the leader of its own process group
	if !s.dead() {
		syscall.Kill(-pid, syscall.SIGHUP) // what a closing terminal window sends
		select {
		case <-s.done:
		case <-time.After(300 * time.Millisecond):
		}
	}
	syscall.Kill(-pid, syscall.SIGKILL)
	s.pty.Close()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
}

func (s *session) snap() (snapshot, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, y := s.term.Cursor()
	idle := time.Since(s.last)
	if s.term.Sync && idle < time.Second { // in the middle of a redraw; terminals stop waiting after about a second
		idle = 0
	}
	return snapshot{s.term.Grid(), x, y, s.term.Hidden}, idle
}

// width is the number of columns of a text in the terminal of this session.
func (s *session) width(text string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Widths().Width(text)
}

func (s *session) send(chunks ...string) {
	for i, c := range chunks {
		if i > 0 {
			time.Sleep(15 * time.Millisecond)
		}
		s.mu.Lock()
		app := s.term.AppCursor
		s.mu.Unlock()
		if app && strings.HasPrefix(c, "\x1b[") && len(c) == 3 { // arrow keys in application mode
			c = "\x1bO" + c[2:]
		}
		s.write(c)
	}
}

// await reads the screen until ok accepts it and the program is quiet. The
// second result is false if the screen was still wrong after the patience time.
// late is how long a quiet screen was wrong before it repaired itself.
func (s *session) await(ok func(snapshot) bool, limit time.Duration) (sn snapshot, good bool, late time.Duration) {
	begin := time.Now()
	var wrongSince time.Time
	first, _ := s.snap()
	time.Sleep(8 * time.Millisecond)
	for {
		sn, idle := s.snap()
		dead := s.dead()
		good := ok(sn)
		if good && (idle > quiet || time.Since(begin) > limit) {
			if !wrongSince.IsZero() {
				late = time.Since(wrongSince)
			}
			s.slowest = max(s.slowest, time.Since(begin)-idle)
			return sn, true, late
		}
		if !good && idle > 250*time.Millisecond && wrongSince.IsZero() && time.Since(begin) > 250*time.Millisecond && !sn.same(first) {
			wrongSince = time.Now().Add(-idle)
		}
		if time.Since(begin) > limit || dead {
			return sn, good, 0
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// settle waits until the screen has not changed for a while.
func (s *session) settle(still, limit time.Duration) {
	begin := time.Now()
	last, _ := s.snap()
	for since := begin; time.Since(since) < still && time.Since(begin) < limit; time.Sleep(10 * time.Millisecond) {
		if sn, _ := s.snap(); !sn.same(last) {
			last, since = sn, time.Now()
		}
	}
}

func rowText(r []term.Cell) string {
	var b strings.Builder
	for _, c := range r {
		b.WriteString(c.S)
	}
	return strings.TrimRight(b.String(), " ")
}

func (sn snapshot) text() []string {
	var out []string
	for _, r := range sn.cells {
		out = append(out, rowText(r))
	}
	return out
}

func (sn snapshot) empty() bool { return strings.TrimSpace(strings.Join(sn.text(), "")) == "" }

func (sn snapshot) same(o snapshot) bool {
	return strings.Join(sn.text(), "\n") == strings.Join(o.text(), "\n")
}

// from returns the text of a row starting at column x.
func (sn snapshot) from(x, y int) string {
	if x >= len(sn.cells[y]) {
		return ""
	}
	return rowText(sn.cells[y][x:])
}

var digits = regexp.MustCompile(`[0-9]+`)

// restored reports whether the screen looks as it did in ref. A row counts if
// it holds the input or some of the typed characters. Numbers do not count, nor
// do rows that change by themselves: clocks and counters are not leftovers.
func (s *session) restored(sn, ref snapshot, typed []string) bool {
	for y := range sn.cells {
		a, b := digits.ReplaceAllString(rowText(sn.cells[y]), "0"), digits.ReplaceAllString(rowText(ref.cells[y]), "0")
		if a == b || s.restless[y] && y != sn.y || y == s.y0 && sn.plain(s.x0, y) == ref.plain(s.x0, y) {
			continue
		}
		if y == sn.y || y == ref.y || y == s.y0 {
			return false
		}
		for _, c := range typed {
			if c != " " && strings.Count(a, c) != strings.Count(b, c) {
				return false
			}
		}
	}
	return true
}

// watch looks for rows that change while no key is pressed.
func (s *session) watch() {
	a, _ := s.snap()
	time.Sleep(1100 * time.Millisecond)
	b, _ := s.snap()
	for y := range a.cells {
		if rowText(a.cells[y]) != rowText(b.cells[y]) {
			s.restless[y] = true
		}
	}
}

// shows reports whether exactly want is at column x: the text matches and no
// leftover letter follows it.
func (sn snapshot) shows(want string, x, y int) bool { return sn.showsAs(norm.NFC, want, x, y) }

func (sn snapshot) showsAs(form norm.Form, want string, x, y int) bool {
	got, want := form.String(sn.from(x, y)), form.String(want)
	rest, ok := strings.CutPrefix(got+strings.Repeat(" ", 4), want)
	if !ok {
		return false
	}
	if r, _ := utf8.DecodeRuneInString(rest); !unicode.IsLetter(r) && !unicode.IsMark(r) && r != unicode.ReplacementChar {
		return true
	}
	// Text in another colour right behind what was typed is a suggestion.
	i := sn.end(form, want, x, y)
	return i > x && i < len(sn.cells[y]) && sn.cells[y][i].Style != sn.cells[y][i-1].Style
}

// end returns the column behind want, which starts at column x, or -1.
func (sn snapshot) end(form norm.Form, want string, x, y int) int {
	text := ""
	for i := x; i < len(sn.cells[y]); i++ {
		if sn.cells[y][i].W > 0 && form.String(text) == form.String(want) {
			return i
		}
		text += sn.cells[y][i].S
	}
	return -1
}

// begins reports whether want is at column x, whatever follows.
func (sn snapshot) begins(want string, x, y int) bool {
	return strings.HasPrefix(norm.NFC.String(sn.from(x, y))+strings.Repeat(" ", 4), norm.NFC.String(want))
}

// plain is the text from column x, without what has another colour than its
// first character: suggestions.
func (sn snapshot) plain(x, y int) string {
	var b strings.Builder
	for _, c := range sn.cells[y][min(x, len(sn.cells[y])):] {
		if c.S == " " || c.Style == sn.cells[y][x].Style {
			b.WriteString(c.S)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

const probe = "abcd"

// errUntestable explains why a program cannot be tested.
type errUntestable struct {
	Why    string
	Screen []string
}

func (e errUntestable) Error() string { return e.Why }

// open starts the program and finds its text input by typing a few letters.
func open(app App, m term.Model) (*session, error) {
	s, err := start(app, m)
	if err != nil {
		return nil, err
	}
	fail := func(sn snapshot, format string, a ...any) (*session, error) {
		s.close()
		return nil, errUntestable{fmt.Sprintf(format, a...), sn.text()}
	}
	begin := time.Now()
	screen, changed := "", begin
	for { // ready: reads keys itself, has drawn something, and the screen has stopped changing
		sn, _ := s.snap()
		last := screen
		if screen = strings.Join(sn.text(), "\n"); digits.ReplaceAllString(screen, "0") != digits.ReplaceAllString(last, "0") {
			changed = time.Now()
		}
		raw, seen := rawMode(s.pty), !sn.empty()
		if app.Ready != "" {
			seen = strings.Contains(screen, app.Ready)
		}
		if raw && seen && (time.Since(changed) > 300*time.Millisecond || time.Since(begin) > app.Start/2) {
			break
		}
		if s.dead() {
			return fail(sn, "the program ended by itself (%s)", s.exit)
		}
		if time.Since(begin) > app.Start {
			if app.Ready != "" && !seen {
				return fail(sn, "%q did not appear within %s", app.Ready, app.Start)
			}
			if !raw {
				return fail(sn, "the program does not read single keys: line editing is done by the operating system")
			}
			return fail(sn, "the program drew nothing within %s", app.Start)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if app.Before != "" {
		for _, k := range splitKeys(app.Before) {
			s.send(k)
			s.settle(300*time.Millisecond, 5*time.Second)
		}
	}
	slow := time.Since(begin) > 1500*time.Millisecond
	for i := 0; i < 5; i++ {
		x, y := s.x0, s.y0
		before, _ := s.snap()
		s.send(probe)
		var ok bool
		at := func(sn snapshot) bool { s.x0, s.y0, ok = find(sn, before); return ok }
		sn, good, _ := s.await(at, 4*time.Second)
		if !good {
			return fail(sn, "typed %q but it did not appear on the screen", probe)
		}
		s.settle(100*time.Millisecond, patience) // the first letters may move the input
		sn, _, _ = s.await(at, patience)
		s.style = sn.cells[s.y0][s.x0].Style
		for range probe {
			s.send(back)
			time.Sleep(20 * time.Millisecond)
		}
		sn, good, _ = s.await(func(sn snapshot) bool { return !strings.HasPrefix(sn.from(s.x0, s.y0), probe[:1]) }, 3*time.Second)
		if !good {
			return fail(sn, "typed %q but Backspace did not remove it", probe)
		}
		s.prompt = rowText(sn.cells[s.y0][:s.x0])
		// Programs that start slowly often still draw things above the input.
		if !slow || i > 0 && x == s.x0 && y == s.y0 {
			break
		}
	}
	return s, nil
}

// find locates the newly typed probe; when it shows up more than once, the one
// next to the cursor wins.
func find(sn, before snapshot) (x, y int, ok bool) {
	best := 1 << 30
	for r, row := range sn.cells {
		for c := 0; c+len(probe) <= len(row); c++ {
			hit, same := true, true
			for i := range probe {
				hit = hit && row[c+i].S == probe[i:i+1]
				same = same && before.cells[r][c+i].S == probe[i:i+1]
			}
			if !hit || same {
				continue
			}
			end := c + len(probe)
			d := 1000 * abs(sn.y-r)
			d += abs(sn.x - end)
			if end < len(row) && row[end].Inverse {
				d = min(d, 1)
			}
			if d < best {
				best, x, y, ok = d, c, r, true
			}
		}
	}
	return
}

func abs(n int) int { return max(n, -n) }

// splitKeys separates escape sequences and control characters from text, so
// that each arrives as its own key press.
func splitKeys(s string) []string {
	var out []string
	for s != "" {
		n := strings.IndexFunc(s, func(r rune) bool { return r < 0x20 })
		switch {
		case n < 0:
			return append(out, s)
		case n > 0:
			out, s = append(out, s[:n]), s[n:]
		default:
			n = 1
			if s[0] == 0x1b && len(s) > 2 && (s[1] == '[' || s[1] == 'O') {
				for n = 2; n < len(s) && (s[n] < 0x40 || s[n] > 0x7e); n++ {
				}
				n = min(n+1, len(s))
			}
			out, s = append(out, s[:n]), s[n:]
		}
	}
	return out
}
