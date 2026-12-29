package check

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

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

// How long a screen may stay wrong before it counts as wrong, and how long it
// must have been quiet before it is read.
const (
	patience = 1200 * time.Millisecond
	quiet    = 30 * time.Millisecond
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

	x0, y0 int // where typed text appears
}

func start(app App, m term.Model) (*session, error) {
	s := &session{app: app, term: term.New(app.Cols, app.Rows, m), last: time.Now(), done: make(chan struct{}), keys: make(chan string, 4096)}
	s.term.KeepCut = m == term.CodePoint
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
	if !strings.Contains(strings.Join(s.cmd.Env, "\n"), "UTF-8") {
		s.cmd.Env = append(s.cmd.Env, "LC_ALL=en_US.UTF-8")
	}
	f, err := pty.StartWithSize(s.cmd, &pty.Winsize{Cols: uint16(app.Cols), Rows: uint16(app.Rows)})
	if err != nil {
		return nil, fmt.Errorf("cannot start %s: %w", app.Command[0], err)
	}
	s.pty = f
	s.term.Reply = func(b []byte) { s.write(string(b)) }
	go func() {
		for k := range s.keys {
			io.WriteString(f, k)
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

func (s *session) close() {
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
	return snapshot{s.term.Grid(), x, y, s.term.Hidden}, time.Since(s.last)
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
	time.Sleep(8 * time.Millisecond)
	for {
		sn, idle := s.snap()
		dead := s.dead()
		good := ok(sn)
		if good && (idle > quiet || time.Since(begin) > limit) {
			if !wrongSince.IsZero() {
				late = time.Since(wrongSince)
			}
			return sn, true, late
		}
		if !good && idle > 250*time.Millisecond && wrongSince.IsZero() && time.Since(begin) > 250*time.Millisecond {
			wrongSince = time.Now().Add(-idle)
		}
		if time.Since(begin) > limit || dead {
			return sn, good, 0
		}
		time.Sleep(5 * time.Millisecond)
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

// shows reports whether exactly want is at column x: the text matches and no
// leftover letter follows it.
func (sn snapshot) shows(want string, x, y int) bool {
	got, want := norm.NFC.String(sn.from(x, y)), norm.NFC.String(want)
	rest, ok := strings.CutPrefix(got+strings.Repeat(" ", 4), want)
	if !ok {
		return false
	}
	for _, r := range rest {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && r != unicode.ReplacementChar
	}
	return true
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
		if t := strings.Join(sn.text(), "\n"); t != screen {
			screen, changed = t, time.Now()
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
			s.await(func(snapshot) bool { return true }, patience)
			time.Sleep(150 * time.Millisecond)
		}
	}
	before, _ := s.snap()
	s.send(probe)
	var ok bool
	sn, good, _ := s.await(func(sn snapshot) bool { s.x0, s.y0, ok = find(sn, before); return ok }, 4*time.Second)
	if !good {
		return fail(sn, "typed %q but it did not appear on the screen", probe)
	}
	for range probe {
		s.send("\x7f")
		time.Sleep(20 * time.Millisecond)
	}
	sn, good, _ = s.await(func(sn snapshot) bool { return !strings.HasPrefix(sn.from(s.x0, s.y0), probe[:1]) }, 3*time.Second)
	if !good {
		return fail(sn, "typed %q but Backspace did not remove it", probe)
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
