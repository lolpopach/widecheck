// Widecheck tests whether a terminal program handles Korean, Japanese and
// Chinese input: it types real text and compares the screen with what the same
// key presses do for ASCII.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/lolpopach/widecheck/internal/check"
	"github.com/lolpopach/widecheck/internal/term"
)

var version = "0.1.0"

//go:embed cases/*.json
var caseFiles embed.FS

const usage = `widecheck types Korean, Japanese and Chinese text into a terminal program and
shows where the cursor, the columns or the characters go wrong.

  widecheck [options] -- your-program [arguments]

It never presses Enter. A full run usually takes about a minute; results appear
as they finish. Exit status: 0 no failures, 1 failures, 2 could not test.

When the text input is not on the first screen:
  --before KEYS     press these keys first, for example '\x05' for Ctrl-E, '\r', 'i'
  --ready TEXT      wait until TEXT is on the screen before typing
  --start SECONDS   how long the program may take to be ready (default 20)

What to test:
  --lang ko,ja      only these languages
  --case ID,ID      only these cases; see --list. The two checks of the
                    terminal cursor, ime-window and ime-window-menu, always run
  --cases DIR       also use the case files in DIR
  --list            show the cases and exit

The run:
  --size 80x24      columns and rows
  --jobs N          programs to run at the same time (default: half the processors, at most 4)
  --json            print a report for programs (see docs/json.md)
  --verbose         also explain notes and untested cases
  --save-raw DIR    keep the bytes the program wrote, one file for each run
  --version
`

func main() {
	stopOnSignal()
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// stopOnSignal ends the tested programs when widecheck is interrupted. They have
// terminals of their own, so Ctrl-C does not reach them.
func stopOnSignal() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		s := (<-c).(syscall.Signal)
		check.Stop()
		os.Exit(128 + int(s))
	}()
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("widecheck", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	var (
		before  = fl.String("before", "", "")
		ready   = fl.String("ready", "", "")
		start   = fl.Float64("start", check.DefaultStart.Seconds(), "")
		lang    = fl.String("lang", "", "")
		ids     = fl.String("case", "", "")
		dir     = fl.String("cases", "", "")
		list    = fl.Bool("list", false, "")
		size    = fl.String("size", "80x24", "")
		jobs    = fl.Int("jobs", min(4, max(1, runtime.NumCPU()/2)), "")
		asJSON  = fl.Bool("json", false, "")
		verbose = fl.Bool("verbose", false, "")
		raw     = fl.String("save-raw", "", "")
		showVer = fl.Bool("version", false, "")
	)
	bad := func(format string, a ...any) int {
		fmt.Fprintln(stderr, "widecheck:", clean(fmt.Sprintf(format, a...)))
		return 2
	}
	if err := fl.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage)
		return 0
	} else if err != nil {
		return bad("%v. Try widecheck --help.", err)
	}
	if *showVer {
		fmt.Fprintln(stdout, "widecheck", version)
		return 0
	}
	cases, err := loadCases(*dir)
	if err != nil {
		return bad("%v", err)
	}
	if cases, err = choose(cases, *lang, *ids); err != nil {
		return bad("%v", err)
	}
	if *list {
		for _, c := range append(check.Cursor, cases...) {
			fmt.Fprintf(stdout, "%-20s %-10s %s\n", c.ID, c.Check, c.Text)
		}
		return 0
	}
	if fl.NArg() == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var cols, rows int
	if n, _ := fmt.Sscanf(*size, "%dx%d", &cols, &rows); n != 2 || cols < 20 || rows < 4 || cols > 500 || rows > 500 {
		return bad("--size must look like 80x24, between 20x4 and 500x500")
	}
	keys, err := strconv.Unquote(`"` + strings.ReplaceAll(*before, `"`, `\"`) + `"`)
	if err != nil {
		return bad(`--before: write control keys as \x05, \r or \x1b`)
	}
	if *start <= 0 || *start > 600 {
		return bad("--start must be between 0 and 600 seconds")
	}
	command := fl.Args()
	if _, err := exec.LookPath(command[0]); err != nil {
		return bad("%v", err)
	}
	r := &check.Runner{Jobs: *jobs, App: check.App{Command: command, Cols: cols, Rows: rows, Before: keys, Ready: *ready, Start: time.Duration(*start * float64(time.Second))}}
	if *raw != "" {
		if err := os.MkdirAll(*raw, 0o755); err != nil {
			return bad("%v", err)
		}
		r.Trace = tracer(*raw, stderr)
	}

	begin := time.Now()
	rep := check.Report{Schema: check.Schema, Version: version, Command: command, Columns: cols, Rows: rows, Results: []check.Result{},
		Summary: map[string]int{check.Pass: 0, check.Fail: 0, check.Note: 0, check.Skip: 0}}
	out := &printer{w: stdout, color: useColor(stdout), verbose: *verbose, quiet: *asJSON, sample: map[string]string{}, shared: map[string]int{}}
	add := func(res check.Result) {
		rep.Results = append(rep.Results, res)
		rep.Summary[res.Status]++
		out.result(res)
	}
	in, first, err := r.Start()
	if err != nil {
		why, screen, ok := check.Untestable(err)
		if !ok {
			return bad("%v", err)
		}
		rep.Error, rep.Screen = why, trim(screen)
		if *asJSON {
			printJSON(stdout, rep)
		} else {
			out.untestable(why, rep.Screen, command)
		}
		return 2
	}
	rep.Input = &in
	out.header(in, cols, rows, len(first)+len(cases))
	for _, res := range first {
		add(res)
	}
	r.Run(cases, add)
	rep.Duration = float64(time.Since(begin).Milliseconds()) / 1000
	if *asJSON {
		printJSON(stdout, rep)
	} else {
		out.summary(rep)
	}
	judged := rep.Results
	if len(cases) > 0 {
		judged = judged[len(first):]
	}
	switch {
	case rep.Summary[check.Fail] > 0:
		return 1
	case !slices.ContainsFunc(judged, func(r check.Result) bool { return r.Status != check.Skip }):
		return 2 // no case could be judged
	}
	return 0
}

func loadCases(dir string) ([]check.Case, error) {
	sub, err := fs.Sub(caseFiles, "cases")
	if err != nil {
		return nil, err
	}
	cases, err := check.LoadCases(sub)
	if err != nil || dir == "" {
		return cases, err
	}
	more, err := check.LoadCases(os.DirFS(dir))
	if err == nil && len(more) == 0 {
		err = fmt.Errorf("no case files in %s", dir)
	}
	return append(cases, more...), err
}

func choose(all []check.Case, lang, ids string) ([]check.Case, error) {
	pick := func(list string, known func(check.Case) string, what string) error {
		if list == "" {
			return nil
		}
		want := strings.Split(list, ",")
		for _, w := range want {
			if !slices.ContainsFunc(all, func(c check.Case) bool { return known(c) == w }) {
				return fmt.Errorf("unknown %s %q", what, w)
			}
		}
		all = slices.DeleteFunc(all, func(c check.Case) bool { return !slices.Contains(want, known(c)) })
		return nil
	}
	if err := pick(lang, func(c check.Case) string { return c.Lang }, "language"); err != nil {
		return nil, err
	}
	if ids == "" {
		return all, nil
	}
	rest := slices.DeleteFunc(strings.Split(ids, ","), func(id string) bool {
		return slices.ContainsFunc(check.Cursor, func(c check.Case) bool { return c.ID == id })
	})
	if len(rest) == 0 { // only the checks that always run
		return nil, nil
	}
	return all, pick(strings.Join(rest, ","), func(c check.Case) string { return c.ID }, "case")
}

func tracer(dir string, stderr io.Writer) func(string, []byte) {
	n := make(chan int, 1)
	n <- 0
	return func(name string, b []byte) {
		i := <-n
		n <- i + 1
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d-%s.raw", i, name)), b, 0o644); err != nil {
			fmt.Fprintln(stderr, "widecheck:", err)
		}
	}
}

func printJSON(w io.Writer, v any) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(v)
	// JSON allows these control characters as they are, but some terminals obey them.
	io.WriteString(w, controls.ReplaceAllStringFunc(b.String(), func(c string) string {
		if c == "\n" {
			return c
		}
		r, _ := utf8.DecodeRuneInString(c)
		return fmt.Sprintf(`\u%04x`, r)
	}))
}

func trim(rows []string) []string {
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// pad to a width in terminal columns
func pad(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-term.CodePoint.Width(s)))
}
