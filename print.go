package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/lolpopach/widecheck/internal/check"
)

type printer struct {
	w                     io.Writer
	color, verbose, quiet bool

	causes []string          // likely causes of the failures so far, in order
	sample map[string]string // the first failure of each cause
	shared map[string]int
}

func useColor(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func (p *printer) paint(code, s string) string {
	if !p.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// line writes text that has gone through clean, and the colours of paint.
func (p *printer) line(format string, a ...any) {
	if !p.quiet {
		fmt.Fprintf(p.w, format+"\n", a...)
	}
}

var controls = regexp.MustCompile("[\x00-\x1f\x7f-\u009f]")

// clean replaces control characters: nothing that comes from a tested program,
// a case file or an argument may reach the terminal as a command.
func clean(s string) string { return controls.ReplaceAllString(s, "\ufffd") }

func cleaned(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = clean(r)
	}
	return out
}

func (p *printer) header(in check.Input, cols, rows, n int) {
	long := ""
	if n > 30 {
		long = " This usually takes about a minute."
	}
	p.line("Found the input at row %d, column %d of %dx%d. %s.%s\n", in.Row, in.Column, cols, rows, count(n, "check"), long)
}

var labels = map[string][2]string{
	check.Pass: {"32", "ok  "},
	check.Fail: {"1;31", "FAIL"},
	check.Note: {"33", "note"},
	check.Skip: {"2", "-   "},
}

var problems = map[string]string{
	"text":      "the text on the screen is wrong",
	"cursor":    "the cursor is in the wrong column",
	"leftovers": "deleting leaves the screen wrong",
	"edge":      "the cursor goes wrong at the right edge",
	"died":      "the program ends",
	"ime":       "the input method window opens in the wrong place",
}

func (p *printer) result(r check.Result) {
	for _, s := range []*string{&r.ID, &r.Text, &r.Did, &r.Expected, &r.Got, &r.Remark, &r.Bug} {
		*s = clean(*s)
	}
	r.Before, r.After = cleaned(r.Before), cleaned(r.After)
	l := labels[r.Status]
	text := r.Text
	if r.Check == "ime" {
		text = ""
	}
	head := fmt.Sprintf("%s  %s %s", p.paint(l[0], l[1]), pad(r.ID, 20), text)
	switch {
	case r.Status == check.Fail:
		first := p.sample[r.Cause]
		if r.Cause != "" {
			if first == "" {
				p.causes = append(p.causes, r.Cause)
				p.sample[r.Cause] = r.ID
			}
			p.shared[r.Cause]++
		}
		if first != "" && !p.verbose {
			p.line("%s  %s; likely the same cause as %s", head, problems[r.Problem], first)
			break
		}
		p.line("%s  %s", head, problems[r.Problem])
		p.detail(r)
	case p.verbose && r.Status != check.Pass:
		p.line("%s  %s", head, r.Remark)
		if r.Status == check.Note {
			p.detail(r)
		}
	case r.Status == check.Note || r.Status == check.Skip:
		p.line("%s  %s", head, p.paint("2", r.Remark))
	case len(r.NotTested) > 0:
		p.line("%s  %s", head, p.paint("2", "("+strings.Join(r.NotTested, " and ")+" not tested)"))
	case r.Remark != "":
		p.line("%s  %s", head, p.paint("2", r.Remark))
	default:
		p.line("%s", strings.TrimRight(head, " "))
	}
}

func (p *printer) detail(r check.Result) {
	if r.Did != "" {
		p.line("      %s", up(r.Did))
	}
	if r.Expected != "" {
		p.line("      expected %s", r.Expected)
		p.line("      got      %s", r.Got)
	}
	p.picture("before", r.Before)
	p.picture("after", r.After)
	if r.Cause != "" {
		p.line("      Likely cause: %s", r.Cause)
	}
	if r.Bug != "" {
		p.line("      %s", p.paint("2", "Similar bug: "+r.Bug))
	}
	p.line("")
}

func (p *printer) picture(name string, rows []string) {
	for i, row := range rows {
		if i == 1 {
			name = ""
		}
		p.line("      %-6s │%s", name, row)
	}
}

func up(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func (p *printer) summary(r check.Report) {
	s := r.Summary
	for _, c := range p.causes {
		if p.shared[c] < 2 {
			continue
		}
		p.line("\n%d failures share one likely cause, a guess from the numbers:\n  %s", p.shared[c], c)
		if strings.HasPrefix(c, "The column is the ") {
			p.line("  Measure the display width instead (wcwidth, go-runewidth, string-width, unicode-width).")
		}
	}
	p.line("\n%d passed, %d failed, %s, %d not tested, in %.1f s.", s[check.Pass], s[check.Fail], count(s[check.Note], "note"), s[check.Skip], r.Duration)
	if s[check.Note]+s[check.Skip] > 0 && !p.verbose {
		p.line("Notes and untested cases are not failures. --verbose says why for each.")
	}
}

func (p *printer) untestable(why string, screen, command []string) {
	screen = cleaned(screen)
	p.line("Could not test: %s.", clean(why))
	if len(screen) > 0 {
		p.line("")
		p.picture("screen", screen)
	}
	c := shell(cleaned(command))
	switch {
	case strings.Contains(why, "ended by itself"):
		p.line("\nRun it without widecheck to see why it ends:\n  %s", c)
	case strings.Contains(why, "read single keys"):
	default:
		p.line(`
If the input is not on this screen, say which keys lead to it (here i; \r is Enter, \x05 is Ctrl-E):
  widecheck --before 'i' -- %s
or which text to wait for:
  widecheck --ready 'Your message' -- %s`, c, c)
	}
}

var plain = regexp.MustCompile(`^[A-Za-z0-9_@%+:,./-][A-Za-z0-9_@%+=:,./-]*$`)

// shell quotes a command so that a shell reads it back as the same arguments.
func shell(command []string) string {
	out := make([]string, len(command))
	for i, a := range command {
		if out[i] = a; !plain.MatchString(a) {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}
