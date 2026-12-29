package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/lolpopach/widecheck/internal/check"
)

type printer struct {
	w                     io.Writer
	color, verbose, quiet bool
}

func useColor(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func (p printer) paint(code, s string) string {
	if !p.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p printer) line(format string, a ...any) {
	if !p.quiet {
		fmt.Fprintf(p.w, format+"\n", a...)
	}
}

func (p printer) header(in check.Input, cols, rows, n int) {
	p.line("Found the input at row %d, column %d of %dx%d. %d cases.\n", in.Row, in.Column, cols, rows, n)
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

func (p printer) result(r check.Result) {
	l := labels[r.Status]
	text := r.Text
	if r.Check == "ime" {
		text = ""
	}
	head := fmt.Sprintf("%s  %s %s", p.paint(l[0], l[1]), pad(r.ID, 20), text)
	switch {
	case r.Status == check.Fail:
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

func (p printer) detail(r check.Result) {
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

func (p printer) picture(name string, rows []string) {
	for i, row := range rows {
		if i == 1 {
			name = ""
		}
		p.line("      %-6s │%s", name, row)
	}
}

func up(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func (p printer) summary(r check.Report) {
	s := r.Summary
	p.line("\n%d passed, %d failed, %d notes, %d not tested, in %.1f s.", s[check.Pass], s[check.Fail], s[check.Note], s[check.Skip], r.Duration)
	if s[check.Note]+s[check.Skip] > 0 && !p.verbose {
		p.line("Notes are not failures: terminals disagree about them. --verbose explains them.")
	}
}

func (p printer) untestable(why string, screen, command []string) {
	p.line("Could not test: %s.\n", why)
	p.picture("screen", screen)
	c := strings.Join(command, " ")
	p.line(`
If the input is not on this screen, say which keys lead to it, or what to wait for:
  widecheck --before 'i' -- %s          press i first (\r is Enter, \x05 is Ctrl-E)
  widecheck --ready 'Your message' -- %s   wait for this text`, c, c)
}
