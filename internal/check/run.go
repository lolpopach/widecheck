// Package check types Korean, Japanese and Chinese text into a program and
// compares what the screen shows with what the same steps show for ASCII.
package check

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/lolpopach/widecheck/internal/term"
)

// Case is one data file in cases/.
type Case struct {
	ID    string `json:"id"`
	Lang  string `json:"lang"`  // ko, ja, zh or any
	Check string `json:"check"` // one of the kinds in steps.go
	Text  string `json:"text"`
	Lead  string `json:"lead,omitempty"` // edge only: typed first, to shift the text by one column
	Why   string `json:"why"`
	Bug   string `json:"bug"`
	// Disputed marks text whose width terminals disagree on. A problem with it
	// is reported as a note, never as a failure.
	Disputed bool `json:"disputed,omitempty"`
}

// LoadCases reads and validates every case file.
func LoadCases(dir fs.FS) ([]Case, error) {
	files, err := fs.Glob(dir, "*.json")
	if err != nil {
		return nil, err
	}
	var out []Case
	for _, f := range files {
		b, err := fs.ReadFile(dir, f)
		if err != nil {
			return nil, err
		}
		var c Case
		d := json.NewDecoder(strings.NewReader(string(b)))
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		u := term.Clusters(c.Text)
		switch {
		case c.ID+".json" != path.Base(f):
			err = fmt.Errorf("id must be the file name")
		case !slices.Contains([]string{"ko", "ja", "zh", "any"}, c.Lang):
			err = fmt.Errorf("lang must be ko, ja, zh or any")
		case kindOf(c.Check) == nil:
			err = fmt.Errorf("unknown check %q", c.Check)
		case len(u) < 2:
			err = fmt.Errorf("text needs at least two characters")
		case c.Check == "word" && !strings.Contains(c.Text, " "):
			err = fmt.Errorf("a word check needs a space in its text")
		case strings.ContainsFunc(c.ID+c.Text+c.Lead+c.Why+c.Bug, unicode.IsControl):
			err = fmt.Errorf("control characters are not allowed")
		case c.Why == "" || !strings.HasPrefix(c.Bug, "https://"):
			err = fmt.Errorf("why and bug (a link) are required")
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, c)
	}
	order := func(c Case) int { return slices.IndexFunc(kinds, func(k kind) bool { return k.name == c.Check }) }
	slices.SortStableFunc(out, func(a, b Case) int {
		if a.Disputed != b.Disputed {
			if b.Disputed {
				return -1
			}
			return 1
		}
		return order(a) - order(b)
	})
	return out, nil
}

// The status of a result.
const (
	Pass = "pass"
	Fail = "fail"
	Note = "note"       // seen, but not a failure: terminals disagree, or it did not happen again
	Skip = "not_tested" // the ASCII control failed or the program lacks the feature
)

// Result is the outcome of one case.
type Result struct {
	ID        string   `json:"id"`
	Lang      string   `json:"lang"`
	Check     string   `json:"check"`
	Text      string   `json:"text"`
	Status    string   `json:"status"`
	Problem   string   `json:"problem,omitempty"` // text, cursor, leftovers, edge, died, ime
	Did       string   `json:"did,omitempty"`
	Expected  string   `json:"expected,omitempty"`
	Got       string   `json:"got,omitempty"`
	WantCol   *int     `json:"expected_column,omitempty"`
	GotCol    *int     `json:"actual_column,omitempty"`
	Cause     string   `json:"likely_cause,omitempty"`
	Remark    string   `json:"remark,omitempty"`
	NotTested []string `json:"not_tested,omitempty"` // parts that were not judged
	Before    []string `json:"before,omitempty"`     // screen rows
	After     []string `json:"after,omitempty"`
	Why       string   `json:"why,omitempty"`
	Bug       string   `json:"bug,omitempty"`

	step int
}

// Input is where the program shows typed text. Columns and rows start at 1.
type Input struct {
	Row    int    `json:"row"`
	Column int    `json:"column"`
	Cursor string `json:"cursor"` // terminal, drawn or none
}

type controlRun struct {
	once sync.Once
	out  []outcome
	edge edgeOutcome
	skip string
	err  error

	slowest time.Duration
}

// Runner tests one program.
type Runner struct {
	App   App
	Jobs  int
	Trace func(name string, raw []byte) // receives the program's output, for --save-raw

	mu       sync.Mutex
	controls map[string]*controlRun
	caret    caret
	room     int          // columns from the start of the input to the end of its row
	alone    sync.RWMutex // held for reading while a program runs
}

// open starts the program. Some refuse to run twice at once, so a failed start
// is tried again after the others have ended.
func (r *Runner) open(m term.Model) (*session, error) {
	r.alone.RLock()
	s, err := open(r.App, m)
	if err == nil {
		return s, nil
	}
	r.alone.RUnlock()
	r.alone.Lock()
	s, err = open(r.App, m)
	r.alone.Unlock()
	if err != nil {
		return nil, err
	}
	r.alone.RLock()
	return s, nil
}

func (r *Runner) finish(s *session, name string) {
	s.close()
	r.alone.RUnlock()
	if r.Trace != nil {
		r.Trace(name, s.raw)
	}
}

// Start finds the input and judges the position of the terminal cursor, which
// is where terminals put the input method window.
func (r *Runner) Start() (Input, []Result, error) {
	r.controls = map[string]*controlRun{}
	begin := time.Now()
	in, res, err := r.baseline(term.CodePoint, patience)
	if err != nil {
		return in, nil, err
	}
	if time.Since(begin) > 3*time.Second { // heavy to start: many copies at once would slow each other down
		r.Jobs = min(r.Jobs, 2)
	}
	if err := r.measure(); err != nil {
		return in, nil, err
	}
	for _, m := range []term.Model{term.Cluster, term.CodePoint} { // look twice again before blaming anyone
		if !slices.ContainsFunc(res, func(x Result) bool { return x.Status == Fail }) {
			break
		}
		_, again, err := r.baseline(m, confirm)
		if err != nil {
			return in, nil, err
		}
		for i := range res {
			if res[i].Status == Fail && (again[i].Status != Fail || again[i].Got != res[i].Got) {
				res[i].Status, res[i].Remark = Note, notAgain
			}
		}
	}
	return in, res, nil
}

// measure finds how many columns of text the row of the input can take. Text
// that wraps or scrolls is judged by the edge check only.
func (r *Runner) measure() error {
	s, err := r.open(term.CodePoint)
	if err != nil {
		return err
	}
	defer r.finish(s, "room")
	text := ""
	r.room = 0
	for n := 1; n <= 32 && n-r.room <= 4; n++ { // a suggestion may hide the first few letters
		text += string(rune('a' + n%23))
		s.send(text[n-1:])
		wx, wy := s.place(text)
		if _, ok, _ := s.await(func(sn snapshot) bool {
			return sn.shows(text, s.x0, s.y0) && caretAt(sn, wx, wy).matches(r.caret)
		}, patience); ok {
			r.room = n
		}
	}
	return nil
}

// Cursor lists the two checks that are not case files and always run.
var Cursor = []Case{
	{ID: "ime-window", Lang: "any", Check: "ime", Text: "abcd", Why: "Terminals open the input method window and draw the unfinished syllable at the terminal cursor. A program that draws its own cursor must still move the real one there, even if it is hidden.", Bug: "https://github.com/anthropics/claude-code/issues/19207"},
	{ID: "ime-window-menu", Lang: "any", Check: "ime", Text: "/", Why: "The same while a menu is open: many chat programs open one when / is typed.", Bug: "https://github.com/earendil-works/pi/pull/5283"},
}

func passed(c Case) Result {
	return Result{ID: c.ID, Lang: c.Lang, Check: c.Check, Text: c.Text, Status: Pass, Why: c.Why, Bug: c.Bug}
}

func (r *Runner) baseline(m term.Model, wait time.Duration) (Input, []Result, error) {
	s, err := r.open(m)
	if err != nil {
		return Input{}, nil, err
	}
	s.patience = wait
	defer r.finish(s, "ime")
	u := strings.Split(Cursor[0].Text, "")
	first, _ := s.snap()
	out := s.run(kindOf("type").steps(u), nil, caret{})
	o := out[len(out)-1]
	if o.died != "" {
		return Input{}, nil, errUntestable{"the program ended while plain ASCII was typed (" + o.died + ")", o.snap.text()}
	}
	if !o.textOK {
		return Input{}, nil, errUntestable{"plain ASCII letters did not stay where they were typed", o.snap.text()}
	}
	wx, wy := s.place(join(u))
	o.snap, _, _ = s.await(func(sn snapshot) bool { return caretAt(sn, wx, wy).real }, s.patience)
	o.caret = caretAt(o.snap, wx, wy)
	r.caret = o.caret
	in := Input{s.y0 + 1, s.x0 + 1, "none"}
	switch {
	case o.caret.exact():
		in.Cursor = "terminal"
	case o.caret.drawn:
		in.Cursor = "drawn"
	case o.caret.real:
		in.Cursor = "terminal"
	}

	idle, menu := passed(Cursor[0]), passed(Cursor[1])
	ime := func(res *Result, before, sn snapshot, wx, wy int, did string) {
		res.Did = did
		if sn.y == wy && sn.x == wx {
			return
		}
		res.Problem = "ime"
		if sn.y == wy && abs(sn.x-wx) == 1 {
			res.Status, res.Remark = Note, "The terminal cursor is one column away from the text cursor."
		} else {
			res.Status = Fail
			res.Expected = fmt.Sprintf("terminal cursor at row %d, column %d", wy+1, wx+1)
			res.Got = fmt.Sprintf("terminal cursor at row %d, column %d", sn.y+1, min(sn.x, s.app.Cols-1)+1)
			res.Cause = "The program draws its own cursor and leaves the terminal cursor where the last redraw ended."
		}
		a, b := wx+1, min(sn.x, s.app.Cols-1)+1
		res.WantCol, res.GotCol = &a, &b
		res.Before, res.After = pictureOf(before, wy, wy, -1, -1), pictureIME(sn, wx, wy)
	}
	ime(&idle, first, o.snap, wx, wy, "typed "+join(u))
	if idle.Status != Fail {
		for range u {
			s.send(back)
		}
		s.await(func(sn snapshot) bool { return !strings.HasPrefix(sn.from(s.x0, s.y0), "a") }, s.patience)
		s.send("/")
		y := -1
		sn, _, _ := s.await(func(sn snapshot) bool {
			y = s.slash(sn, o.snap)
			return y >= 0 && sn.y == y && sn.x == s.x0+1+o.caret.off
		}, s.patience)
		if y >= 0 {
			ime(&menu, o.snap, sn, s.x0+1, y, "typed /")
		} else {
			menu.Status, menu.Remark = Skip, "Typing / did not put it in the input, or it could not be found."
		}
	} else {
		menu.Status, menu.Remark = Skip, "The terminal cursor is already in the wrong place without a menu."
	}
	return in, []Result{idle, menu}, nil
}

// slash finds the row of the input after / was typed: a menu may have moved it.
// Rows of the menu may look like the input too (│ /help), so it is the row with
// the cursor behind the /, or else the only one with nothing after it. -1 means
// that it cannot be told.
func (s *session) slash(sn, before snapshot) int {
	found, n := -1, 0
	for y, row := range sn.cells {
		if row[s.x0].S != "/" || rowText(row[:s.x0]) != rowText(before.cells[s.y0][:s.x0]) {
			continue
		}
		if y == sn.y && sn.x == s.x0+1 {
			return y
		}
		if !slices.ContainsFunc(row[s.x0+1:], func(c term.Cell) bool { return !frame(c) }) {
			found, n = y, n+1
		}
	}
	if n != 1 {
		return -1
	}
	return found
}

func controlText(c Case) []string {
	if c.Check == "edge" {
		return strings.Split("ab cd ef gh jk lm no", " ")
	}
	return ascii(term.Clusters(c.Text))
}

// control runs the ASCII version of a case, once for each shape of text.
func (r *Runner) control(c Case, m term.Model) *controlRun {
	u := controlText(c)
	key := fmt.Sprint(c.Check, "|", c.Lead, "|", join(u), "|", m)
	r.mu.Lock()
	k := r.controls[key]
	if k == nil {
		k = &controlRun{}
		r.controls[key] = k
	}
	r.mu.Unlock()
	k.once.Do(func() { k.run(r, c, m, u) })
	return k
}

// edgeControl needs ASCII to pass with an even and an odd start: only one of
// them fills rows to the last column. Together they show where rows start.
func (r *Runner) edgeControl(c Case, m term.Model) *controlRun {
	k := r.control(c, m)
	other := c
	if other.Lead = "x"; c.Lead != "" {
		other.Lead = ""
	}
	o := r.control(other, m)
	if k.err != nil || k.skip != "" || !k.edge.ok {
		return k
	}
	if o.err != nil || o.skip != "" || !o.edge.ok {
		return o
	}
	both := &controlRun{edge: k.edge, slowest: max(k.slowest, o.slowest)}
	both.edge.margin = maps.Clone(k.edge.margin)
	maps.Copy(both.edge.margin, o.edge.margin)
	return both
}

func (k *controlRun) run(r *Runner, c Case, m term.Model, u []string) {
	var s *session
	if s, k.err = r.open(m); k.err != nil {
		return
	}
	defer r.finish(s, "ascii-"+c.Check)
	s.slowest = 0
	kd := kindOf(c.Check)
	if kd.needs != nil {
		if k.skip = kd.needs(s); k.skip != "" {
			return
		}
	}
	if c.Check == "edge" {
		k.edge = s.edge(u, c.Lead, r.caret, nil, s.app.Cols*4/3)
	} else {
		k.out = s.run(kd.steps(u), nil, r.caret)
	}
	k.slowest = s.slowest
}

// slow runs the control again, now, and reports how long the program needed
// for plain letters if that is too long to blame it for anything.
func (r *Runner) slow(c Case) (string, bool) {
	old, now := r.control(c, term.CodePoint), &controlRun{}
	now.run(r, c, term.CodePoint, controlText(c))
	switch {
	case now.err != nil:
		return "The program did not start again: " + now.err.Error() + ".", true
	case now.slowest > tooSlow || old.slowest > tooSlow:
		return fmt.Sprintf("The program needed %d ms for a plain letter, too long to judge it. Try --jobs 1 or a machine with less to do.", max(now.slowest, old.slowest).Milliseconds()), true
	case now.edge.ok != old.edge.ok || !slices.EqualFunc(now.out, old.out, func(a, b outcome) bool {
		return a.textOK == b.textOK && a.sameOK == b.sameOK && a.caret.none() == b.caret.none() && a.died == b.died
	}):
		return "ASCII text did not give the same result twice.", true
	}
	return "", false
}

// Run tests the cases, several at a time, and emits results in order.
func (r *Runner) Run(cases []Case, emit func(Result)) {
	out := make([]chan Result, len(cases))
	slots := make(chan struct{}, max(1, r.Jobs))
	for i := range out {
		out[i] = make(chan Result, 1)
	}
	go func() {
		for i, c := range cases {
			slots <- struct{}{}
			go func() {
				out[i] <- r.judge(c)
				<-slots
			}()
		}
	}()
	for i := range out {
		emit(<-out[i])
	}
}

// judge reports a failure only if the same step fails in the same way in a
// second fresh process, the case also fails in a third one with the other
// terminal model, and plain ASCII, typed in between, is quick and right.
func (r *Runner) judge(c Case) Result {
	res := r.once(c, term.CodePoint, patience)
	if res.Status == Pass && c.Disputed {
		if b := r.once(c, term.Cluster, confirm); b.Status == Fail {
			b.Status, b.Remark, b.Cause = Note, disagree, ""
			return b
		}
	}
	if res.Status != Fail {
		return res
	}
	again := r.once(c, term.CodePoint, confirm)
	if why, slow := r.slow(c); slow {
		res = passed(c)
		res.Status, res.Remark = Skip, why
		return res
	}
	if again.Status != Fail || again.step != res.step || again.Problem != res.Problem || again.Got != res.Got {
		res.Status, res.Remark, res.Cause = Note, notAgain, ""
		return res
	}
	if b := r.once(c, term.Cluster, confirm); c.Disputed || b.Status != Fail {
		res.Status, res.Remark, res.Cause = Note, disagree, ""
	}
	return res
}

const notAgain = "This did not happen again in a second run."
const asciiToo = "ASCII text does not pass this check either."
const disagree = "Terminals disagree here, so this is not counted as a failure."

// once runs a case in one fresh process.
func (r *Runner) once(c Case, m term.Model, wait time.Duration) Result {
	res := passed(c)
	skip := func(why string) Result {
		res.Status, res.Remark = Skip, why
		return res
	}
	k := r.control(c, m)
	if c.Check == "edge" {
		k = r.edgeControl(c, m)
	}
	switch {
	case k.err != nil:
		return skip("The program did not start again: " + k.err.Error() + ".")
	case k.skip != "":
		return skip(strings.ToUpper(k.skip[:1]) + k.skip[1:] + ".")
	case c.Check == "edge" && r.caret.none():
		return skip("The program shows no cursor that can be followed.")
	case c.Check == "edge" && k.edge.what == "rows":
		return skip("The program breaks its rows in a way that could not be followed.")
	case c.Check == "edge" && !k.edge.ok:
		return skip(asciiToo + " (" + k.edge.do + ")")
	}
	u := term.Clusters(c.Text)
	if need := m.Width(c.Text) + 1; c.Check != "edge" && need > r.room {
		return skip(fmt.Sprintf("The text needs %d columns and the input has %d. Try a wider --size.", need, r.room))
	}
	s, err := r.open(m)
	if err != nil {
		return skip("The program did not start again: " + err.Error() + ".")
	}
	end := sync.OnceFunc(func() { r.finish(s, c.ID) }) // before another copy starts
	defer end()
	s.patience = wait
	if c.Check == "edge" {
		e := s.edge(u, c.Lead, r.caret, &k.edge, s.app.Cols*4/3)
		if e.what == "full" {
			return skip("The input took no more text: it may have a limit in bytes.")
		}
		if end(); e.what == "died" && !r.longOK(c, m) {
			return skip(longToo)
		}
		edgeResult(&res, s, e, r.caret, u)
		return res
	}
	steps := kindOf(c.Check).steps(u)
	out := s.run(steps, k.out, r.caret)
	judged, missing := false, map[string]bool{}
	named := slices.ContainsFunc(steps, func(s step) bool { return s.key })
	for i, o := range out {
		if i >= len(k.out) || k.out[i].died != "" {
			return skip(asciiToo)
		}
		ctl := k.out[i]
		judged = judged || (ctl.textOK || !ctl.caret.none()) && (steps[i].key || !named)
		if !ctl.textOK && steps[i].last == "" {
			missing["text"] = true
		}
		if !ctl.sameOK {
			missing["leftovers"] = true
		}
		if ctl.caret.none() || !ctl.seen {
			missing["cursor"] = true
		}
		var problems []string
		if o.died != "" {
			problems = append(problems, "died")
		} else {
			if ctl.textOK && !o.textOK {
				problems = append(problems, "text")
			}
			if ctl.sameOK && !o.sameOK {
				problems = append(problems, "leftovers")
			}
			if !o.caretOK && !ctl.caret.none() {
				problems = append(problems, "cursor")
			}
		}
		if len(problems) > 0 {
			end()
			// The first problem that a known mistake explains is the failure.
			for _, p := range problems {
				if why := r.cause(s, c, m, steps, out, i, p, ctl); (why != "" || p == "died") && res.Problem == "" {
					explain(&res, s, steps, out, i, p, ctl)
					res.Status, res.Cause = Fail, why
				}
			}
			if res.Problem == "" {
				explain(&res, s, steps, out, i, problems[0], ctl)
				res.Status, res.Remark = Note, intended[problems[0]]
			}
			if text := res.Problem == "text"; text || res.Problem == "died" {
				switch {
				case text && len(c.Text)+len("x") > r.room:
					return skip(fmt.Sprintf("The text has %d bytes and the input took only %d ASCII letters: a limit could explain what is missing. Try a wider --size.", len(c.Text), r.room))
				case text && o.snap.showsAs(norm.NFKC, steps[i].text, s.x0, o.y):
					return skip("The program turns these characters into others that mean the same.")
				case !r.longOK(c, m):
					return skip(longToo)
				}
			}
			return res
		}
		if o.late > 0 && res.Remark == "" {
			res.Remark = fmt.Sprintf("After %q the screen was wrong for %d ms and then repaired itself.", steps[i].do, o.late)
		}
	}
	for _, p := range []string{"text", "cursor", "leftovers"} {
		if missing[p] {
			res.NotTested = append(res.NotTested, p)
		}
	}
	if !judged {
		return skip(asciiToo)
	}
	return res
}

const longToo = "Plain letters do not pass either when there are as many as this text has bytes."

// intended is said where the result is unexpected and nothing shows a mistake.
var intended = map[string]string{
	"text":      "The program changes the text. That may be intended, so this is not counted.",
	"leftovers": "The screen is not the same as before, but no known mistake explains it, so this is not counted.",
	"edge":      "The cursor could not be followed at the edge, but no known mistake explains it, so this is not counted.",
	"cursor":    "The cursor is not where it belongs, but no known mistake explains the place, so this is not counted.",
}

// longOK reports whether the program treats as many ASCII letters as the text
// has bytes like it treats a few.
func (r *Runner) longOK(c Case, m term.Model) bool {
	s, err := r.open(m)
	if err != nil {
		return false
	}
	defer r.finish(s, "long-"+c.Check)
	s.patience = confirm
	if c.Check == "edge" {
		return s.edge(controlText(c), c.Lead, r.caret, nil, s.app.Cols*2).what != "died"
	}
	short := r.control(c, m).out
	exact := !slices.ContainsFunc(short, func(o outcome) bool { return !o.textOK })
	return !slices.ContainsFunc(s.run(kindOf(c.Check).steps(long(term.Clusters(c.Text))), nil, r.caret), func(o outcome) bool {
		return o.died != "" || exact && !o.textOK
	})
}

func explain(res *Result, s *session, steps []step, out []outcome, i int, problem string, ctl outcome) {
	st, o := steps[i], out[i]
	res.Problem, res.Did, res.step = problem, st.do, i
	prev := o.snap
	if i > 0 {
		prev = out[i-1].snap
	}
	want, got := -1, -1
	switch problem {
	case "died":
		res.Expected, res.Got = "the program keeps running", "it ended: "+o.died
	case "text":
		res.Expected, res.Got = quote(st.text), quote(clip(o.snap.from(s.x0, o.y), 60))
	case "leftovers":
		res.Expected, res.Got = "the same screen as before the deleted characters were typed", "a different screen"
	case "cursor":
		want = o.wantX + ctl.caret.off
		if ctl.caret.drawn && !ctl.caret.exact() {
			want = o.wantX
			res.Expected, res.Got = fmt.Sprintf("drawn cursor at column %d", want+1), "it is not there"
		} else {
			if x := o.wantX; ctl.caret.off == 1 && x < s.app.Cols && o.snap.cells[o.y][x].W == 2 {
				want++ // on the far side of a wide character
			}
			got = min(o.gotX, s.app.Cols)
			res.Expected, res.Got = fmt.Sprintf("cursor at column %d", want+1), fmt.Sprintf("cursor at column %d", got+1)
			if o.gotY != o.y {
				res.Got = fmt.Sprintf("cursor at row %d, column %d", o.gotY+1, got+1)
			}
			g := got + 1
			res.GotCol = &g
		}
		w := want + 1
		res.WantCol = &w
	}
	from, to := o.y, o.y
	if problem == "died" || problem == "leftovers" {
		from, to = 0, len(o.snap.cells)-1
	}
	res.Before, res.After = pictureOf(prev, from, to, -1, -1), pictureOf(o.snap, from, to, want, got)
}

// cause names the mistake about widths or units that explains what is wrong, or
// returns "". Without one only the end of the program is a failure: it may well
// change the text or move the cursor on purpose.
func (r *Runner) cause(s *session, c Case, m term.Model, steps []step, out []outcome, i int, problem string, ctl outcome) string {
	st, o := steps[i], out[i]
	switch problem {
	case "died":
		if c.Check == "split" && r.wholeOK(c, m) {
			return "The program ends when the bytes of a character arrive in two reads."
		}
	case "text":
		broken := strings.ContainsRune(o.snap.plain(s.x0, o.y), utf8.RuneError)
		switch {
		case c.Check == "split" && (broken || r.wholeOK(c, m)):
			return "Each read is decoded on its own, so a character whose bytes arrive in two reads is lost."
		case broken && strings.ContainsFunc(st.text+st.last, func(r rune) bool { return r > 0xffff }):
			return "This character is two UTF-16 units, and the program cut between them."
		case broken:
			return "The program cut inside a character."
		case st.same > 0 && s.stale(out[i-1].snap, o.snap, out[st.same-1].snap, o.y, term.Clusters(c.Text)):
			return "The program erased fewer columns than the characters take."
		}
	case "leftovers":
		if s.stale(out[i-1].snap, o.snap, out[st.same-1].snap, o.y, term.Clusters(c.Text)) {
			return "The program erased fewer columns than the characters take."
		}
	case "cursor":
		if !ctl.caret.exact() || o.gotY != o.y {
			return ""
		}
		g, p := o.gotX-s.x0, st.before
		w, half := s.width(p), inside(o.snap)
		switch {
		case !o.textOK && !half: // it may be right for the text that is shown
			return ""
		case i > 0 && st.text == steps[i-1].text && (g < w) == (len(p) < len(steps[i-1].before)) && s.boundary(st.text, g):
			return "" // an arrow key went further than one character: that may be intended
		case g == utf8.RuneCountInString(p) && g != w:
			return "The column is the number of characters. These characters take two columns each."
		case g == len(utf16.Encode([]rune(p))) && g != w:
			return "The column is the length in UTF-16 units, not in terminal columns."
		case g == len(p) && g != w && utf8.RuneCountInString(p) > 1: // one character of three bytes proves nothing
			return "The column is the number of bytes, not of terminal columns."
		case i > 0 && moved(out[i-1].gotX-o.gotX, steps[i-1].before, p):
			return "The cursor moved one column over a character that takes two."
		case half:
			return "The cursor is between the two columns of a character."
		}
	}
	return ""
}

// boundary reports whether column x of the text is a place for the cursor.
func (s *session) boundary(text string, x int) bool {
	w := 0
	for _, c := range term.Clusters(text) {
		if w >= x {
			break
		}
		w += s.width(c)
	}
	return w == x
}

// wholeOK reports whether the program shows the text when no character is cut.
func (r *Runner) wholeOK(c Case, m term.Model) bool {
	s, err := r.open(m)
	if err != nil {
		return false
	}
	defer r.finish(s, c.ID+"-whole")
	s.patience = confirm
	o := s.run(kindOf("commit").steps(term.Clusters(c.Text)), nil, r.caret)[0]
	return o.died == "" && o.textOK
}

// stale reports whether a deleted character is still where it was, right of the
// cursor, though the row has changed. ref is the screen without it.
func (s *session) stale(prev, now, ref snapshot, y int, typed []string) bool {
	if now.x < s.x0 || now.y != y || now.from(s.x0, y) == prev.from(s.x0, y) || s.copies(now, typed) <= s.copies(ref, typed) {
		return false
	}
	for x := now.x; x < len(now.cells[y]); x++ {
		if s.typedAt(now, x, y, typed) && prev.cells[y][x].S == now.cells[y][x].S && ref.cells[y][x].S != now.cells[y][x].S {
			return true
		}
	}
	return false
}

// moved reports whether the cursor went as many columns as there are characters
// between two places in the text.
func moved(columns int, a, b string) bool {
	n := len(term.Clusters(a)) - len(term.Clusters(b))
	return n != 0 && columns == n
}

func edgeResult(res *Result, s *session, e edgeOutcome, usual caret, typed []string) {
	if e.ok {
		return
	}
	res.Status, res.Did, res.step = Fail, e.do, e.n
	if res.Cause = s.edgeCause(e, usual, typed); res.Cause == "" {
		res.Status, res.Remark = Note, intended[map[string]string{"edge": "edge", "back": "leftovers"}[e.what]]
	}
	from, to := max(0, min(s.y0, e.after.y, e.before.y)-1), min(len(e.after.cells)-1, max(s.y0, e.after.y, e.before.y)+1)
	switch e.what {
	case "died":
		res.Problem, res.Expected, res.Got = "died", "the program keeps running", fmt.Sprintf("it ended after %d characters: %s", e.n, e.why)
		from, to = 0, len(e.after.cells)-1
	case "edge":
		res.Problem, res.Expected, res.Got = "edge", "the cursor right after the last character typed", fmt.Sprintf("cursor at row %d, column %d", e.after.y+1, min(e.after.x, s.app.Cols-1)+1)
	case "back":
		res.Problem, res.Expected, res.Got = "leftovers", "the same screen as before the deleted characters were typed", "a different screen"
		res.Before = pictureOf(e.want, from, to, -1, -1)
		res.After = pictureOf(e.after, from, to, -1, -1)
		return
	}
	res.Before, res.After = pictureOf(e.before, from, to, -1, e.before.x), pictureOf(e.after, from, to, -1, e.after.x)
}

func quote(s string) string { return "“" + s + "”" }

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// pictureOf returns screen rows, without the empty ones at both ends. When a
// column is given, a line below the cursor row marks it.
func pictureOf(sn snapshot, from, to, want, got int) []string {
	rows := sn.text()
	for from < to && rows[from] == "" {
		from++
	}
	for to > from && rows[to] == "" {
		to--
	}
	var out []string
	for y := from; y <= to; y++ {
		out = append(out, rows[y])
		if y == sn.y && got >= 0 {
			out = append(out, strings.Repeat(" ", min(got, len(sn.cells[0])-1))+"^ cursor")
		}
		if (y == sn.y || from == to) && want >= 0 {
			out = append(out, strings.Repeat(" ", min(want, len(sn.cells[0])-1))+"^ expected")
		}
	}
	return out
}

func pictureIME(sn snapshot, wx, wy int) []string {
	from, to := min(wy, sn.y), max(wy, sn.y)
	rows := sn.text()
	var out []string
	for y := from; y <= to; y++ {
		out = append(out, rows[y])
		if y == wy {
			out = append(out, strings.Repeat(" ", wx)+"^ you type here")
		}
		if y == sn.y {
			x := min(sn.x, len(sn.cells[0])-1)
			if mark := "^ input method window opens here"; x+len(mark) > len(sn.cells[0]) {
				out = append(out, strings.Repeat(" ", max(0, x-len(mark)+1))+"input method window opens here ^")
			} else {
				out = append(out, strings.Repeat(" ", x)+mark)
			}
		}
	}
	return out
}

// Version of the JSON report. It changes only when a field changes meaning.
const Schema = 1

// Report is the --json output.
type Report struct {
	Schema   int            `json:"schema"`
	Version  string         `json:"widecheck"`
	Command  []string       `json:"command"`
	Columns  int            `json:"columns"`
	Rows     int            `json:"rows"`
	Input    *Input         `json:"input,omitempty"`
	Error    string         `json:"error,omitempty"` // why the program could not be tested
	Screen   []string       `json:"screen,omitempty"`
	Results  []Result       `json:"results"`
	Summary  map[string]int `json:"summary"`
	Duration float64        `json:"seconds"`
}

// Untestable returns the reason and the screen if the program cannot be tested.
func Untestable(err error) (string, []string, bool) {
	e, ok := err.(errUntestable)
	return e.Why, e.Screen, ok
}

// DefaultStart is how long a program may take to be ready.
const DefaultStart = 20 * time.Second
