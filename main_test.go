package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lolpopach/widecheck/internal/check"
	"github.com/lolpopach/widecheck/internal/term"
)

// The test binary doubles as the programs under test: small line editors, each
// with one mistake that real programs have made.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "fake" {
		fake(os.Args[2])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "main" {
		os.Args = os.Args[1:]
		main()
	}
	// Tested programs may write files where they run.
	action, _ = os.ReadFile("action.yml")
	dir, err := os.MkdirTemp("", "widecheck")
	if err == nil {
		err = os.Chdir(dir)
	}
	if err != nil {
		panic(err)
	}
	flag.Parse()
	flag.Set("test.parallel", "10") // they mostly wait, whatever the number of processors
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var action []byte

func fake(mode string) {
	switch mode {
	case "quits":
		fmt.Println("bye")
		os.Exit(3)
	case "burn":
		for end := time.Now().Add(time.Minute); time.Now().Before(end); {
		}
		return
	case "stubborn": // does not go away when its terminal closes
		signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
		os.WriteFile(os.Getenv("STUBBORN"), fmt.Appendf(nil, "%d ", os.Getpid()), 0o644)
		time.Sleep(time.Minute)
		return
	case "cooked":
		fmt.Print("name? ")
		io.Copy(io.Discard, os.Stdin)
		return
	}
	c := exec.Command("stty", "raw", "-echo")
	c.Stdin = os.Stdin
	if err := c.Run(); err != nil {
		panic(err)
	}
	switch mode {
	case "silent":
		time.Sleep(time.Minute)
	case "deaf":
		fmt.Print("press any key")
		io.Copy(io.Discard, os.Stdin)
		return
	case "hostile": // answers every key with broken sequences
		fmt.Print("> ")
		b := make([]byte, 64)
		for {
			n, err := os.Stdin.Read(b)
			if err != nil {
				return
			}
			fmt.Printf("%s\x1b[999999999999;-1H\x1b[?;;;h\x1b]0;\x1b[99999999b\xff\xfe\u200d\u0301\x1b[%dC\x9b\x1b[2;1r\x1bP\x1b\\\u0085\u009b2J\u0301\u0301", b[:n], n)
		}
	}
	width := func(s string) int {
		if mode == "chars" {
			return utf8.RuneCountInString(s)
		}
		return term.Cluster.Width(s)
	}
	var left, right []string                // characters before and after the cursor
	wrap := func(prompt string, room int) { // rows of the given width, the later ones indented
		fmt.Print("\x1b[H\x1b[J" + prompt)
		x, y, cx, cy := 0, 0, 0, 0
		for i, c := range append(slices.Clone(left), right...) {
			if x+width(c) > room {
				x, y = 0, y+1
				fmt.Print("\r\n" + strings.Repeat(" ", len(prompt)))
			}
			fmt.Print(c)
			x += width(c)
			if i == len(left)-1 {
				cx, cy = x, y
			}
		}
		if cx == room {
			cx, cy = 0, cy+1
		}
		if mode == "suggests" && len(left) == 1 && len(right) == 0 {
			fmt.Print("\x1b[2mliases\x1b[0m")
		}
		fmt.Printf("\x1b[%d;%dH", cy+1, len(prompt)+cx+1)
	}
	keys, stalled := 0, false
	odd, unusual := designs[mode]
	for _, more := range []map[string]design{changes, mistakes} {
		if d, ok := more[mode]; ok {
			odd, unusual = d, true
		}
	}
	if unusual {
		fmt.Print("\x1b[?2004h")
	}
	var mu sync.Mutex
	draw := func() {
		if unusual {
			fmt.Print("\x1b[H\x1b[2J" + odd.draw(strings.Join(left, ""), strings.Join(right, "")))
			return
		}
		switch mode {
		case "slow": // late by a different time for each key, and now and then by a lot
			keys++
			time.Sleep(time.Duration(keys*keys*37%400) * time.Millisecond)
			if (keys+os.Getpid())%5 == 0 {
				time.Sleep(1500 * time.Millisecond)
			}
		case "stalls": // quick, except for the first wide character it sees
			if all := strings.Join(left, ""); !stalled && len(all) != utf8.RuneCountInString(all) {
				stalled = true
				time.Sleep(2 * time.Second)
			}
		case "wraps":
			wrap("> ", 77)
			return
		case "suggests":
			wrap("$ ", 78)
			return
		case "narrow":
			wrap(strings.Repeat("~/longpath", 7)+"> ", 7)
			return
		}
		room := 70
		from := len(left)
		for w := 0; from > 0; from-- {
			if w += width(left[from-1]); w > room {
				break
			}
		}
		fmt.Print("\r\x1b[K> " + strings.Join(left[from:], ""))
		col := 2 + width(strings.Join(left[from:], ""))
		rest := room - col
		for _, r := range right {
			if rest -= width(r); rest < 0 {
				break
			}
			fmt.Print(r)
		}
		if mode == "parked" { // draws its own cursor, forgets the real one
			under := " "
			if len(right) > 0 {
				under = right[0]
			}
			fmt.Printf("\r\x1b[%dC\x1b[7m%s\x1b[0m\x1b[5;1H\x1b[2K-- status --\x1b[1;1H", col, under)
			fmt.Print("\x1b[5;13H")
			return
		}
		fmt.Printf("\r\x1b[%dC", col)
	}
	if mode == "parked" {
		clean := draw
		draw = func() { fmt.Print("\x1b[1;1H"); clean() }
	}
	draw()
	if odd.tick > 0 {
		go func() {
			for range time.Tick(odd.tick) {
				mu.Lock()
				draw()
				mu.Unlock()
			}
		}()
	}
	accept := func(r rune) string {
		if odd.accept == nil {
			return string(r)
		}
		return odd.accept(strings.Join(left, "")+strings.Join(right, ""), r)
	}
	buf := make([]byte, 1024)
	var in []byte
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		mu.Lock()
		in = append(in, buf[:n]...)
		if mode == "splits" {
			in = []byte(strings.ToValidUTF8(string(in), "\ufffd"))
		} else if mode == "drops" {
			in = []byte(strings.ToValidUTF8(string(in), ""))
		}
		for len(in) > 0 {
			s := string(in)
			switch {
			case strings.HasPrefix(s, "\x1b[D"), strings.HasPrefix(s, "\x1b[C"):
				if s[2] == 'D' && len(left) > 0 {
					n := 1
					if odd.step != nil {
						n = odd.step(left)
					}
					right = append(slices.Clone(left[len(left)-n:]), right...)
					left = left[:len(left)-n]
				} else if s[2] == 'C' && len(right) > 0 {
					left, right = append(left, right[0]), right[1:]
				}
				in = in[3:]
			case strings.HasPrefix(s, "\x1b[200~"):
				text, _, whole := strings.Cut(s[6:], "\x1b[201~")
				if !whole {
					goto wait
				}
				in = in[len(text)+12:]
				if odd.paste != nil {
					text = odd.paste(text)
				}
				for _, r := range text {
					left = term.Clusters(strings.Join(left, "") + accept(r))
				}
			case strings.HasPrefix(s, "\x1b[3~"):
				if len(right) > 0 {
					right = right[1:]
				}
				in = in[4:]
			case in[0] == 0x17: // Ctrl-W
				all := strings.TrimRight(strings.Join(left, ""), " ")
				left = term.Clusters(all[:strings.LastIndex(all, " ")+1])
				in = in[1:]
			case in[0] == 0x7f:
				if len(left) > 0 && odd.back != nil {
					left = odd.back(left)
				} else if len(left) > 0 {
					left = left[:len(left)-1]
				}
				in = in[1:]
			case in[0] < 0x20:
				in = in[1:]
			case !utf8.FullRune(in):
				goto wait
			default:
				r, n := utf8.DecodeRune(in)
				if mode == "dies" && len(left) > 1 && r > 0x1100 {
					panic("line too wide")
				}
				left = term.Clusters(strings.Join(left, "") + accept(r))
				in = in[n:]
			}
		}
	wait:
		draw()
		mu.Unlock()
	}
}

func widecheck(t *testing.T, mode string, args ...string) (int, check.Report, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(append(append([]string{"--json", "--jobs=4"}, args...), "--", os.Args[0], "fake", mode), &out, &errs)
	var rep check.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("not JSON: %v\n%s%s", err, out.String(), errs.String())
	}
	return code, rep, out.String()
}

func failing(rep check.Report) (ids []string) {
	for _, r := range rep.Results {
		if r.Status == check.Fail {
			ids = append(ids, r.ID+":"+r.Problem)
		}
	}
	return
}

func TestCorrectProgramPasses(t *testing.T) {
	t.Parallel()
	code, rep, _ := widecheck(t, "good")
	if code != 0 || rep.Summary[check.Fail] != 0 || rep.Summary[check.Pass] < 25 {
		t.Fatalf("exit %d, %v, failing %v", code, rep.Summary, failing(rep))
	}
}

// Each of these once made widecheck blame a correct program.
func TestNoFalseAlarms(t *testing.T) {
	for _, mode := range []string{"wraps", "suggests", "stalls"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			code, rep, raw := widecheck(t, mode, "--case=ko-type,zh-left,ko-edge,ko-edge-odd,ja-edge,zh-edge-odd")
			if len(failing(rep)) > 0 || mode != "stalls" && rep.Summary[check.Pass] != 8 {
				t.Errorf("exit %d, %v\n%s", code, rep.Summary, raw)
			}
		})
	}
	t.Run("narrow", func(t *testing.T) {
		t.Parallel()
		code, rep, raw := widecheck(t, "narrow", "--case=ko-type,zh-left")
		if len(failing(rep)) > 0 || code != 2 {
			t.Errorf("exit %d\n%s", code, raw)
		}
	})
}

// Correct programs of unusual design. Twelve of them were once blamed.
func TestUnusualDesigns(t *testing.T) {
	for name := range designs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code, rep, raw := widecheck(t, name, "--jobs=2", "--case=ko-type,ko-commit,ko-paste,zh-paste,ko-left,zh-fullwidth-left,ko-insert,ko-backspace,ko-delete,ko-word,ko-edge-odd,ja-edge")
			notes := slices.ContainsFunc(rep.Results, func(r check.Result) bool { return r.Status == check.Note && r.Check != "ime" })
			if len(failing(rep)) > 0 || notes || code != 0 && name != "centred" {
				t.Errorf("exit %d, %v, failing %v\n%s", code, rep.Summary, failing(rep), raw)
			}
			t.Log(rep.Summary)
		})
	}
}

// Programs that change the text on purpose. Notes are fine, failures are not.
func TestChangesAreNotBlamed(t *testing.T) {
	for name := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, rep, raw := widecheck(t, name, "--jobs=2", "--case=ko-type,ko-rewrite,ko-paste,zh-paste,ko-backspace,ko-left,zh-fullwidth-left,ko-insert,ko-mixed-insert,ko-word,ko-edge,ko-edge-odd")
			if rep.Error != "" || len(failing(rep)) > 0 || rep.Summary[check.Pass] < 1 {
				t.Errorf("%v, failing %v\n%s", rep.Summary, failing(rep), raw)
			}
			t.Log(rep.Summary)
		})
	}
}

// A slow program on a busy machine may be untestable, but never wrong. This runs
// alone: tests that are not parallel come first.
func TestSlowProgramIsNotBlamed(t *testing.T) {
	for range max(1, runtime.NumCPU()-2) {
		c := exec.Command(os.Args[0], "fake", "burn")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { c.Process.Kill(); c.Wait() }()
	}
	code, rep, raw := widecheck(t, "slow", "--case=ko-type,ko-split")
	t.Log(rep.Summary)
	if code == 1 || len(failing(rep)) > 0 {
		t.Errorf("exit %d\n%s", code, raw)
	}
}

func TestMistakesAreFound(t *testing.T) {
	for _, c := range []struct{ mode, args, want string }{
		{"chars", "--case=ko-type,zh-left", "ko-type:cursor"},
		{"parked", "--case=ko-type", "ime-window:ime"},
		{"splits", "--case=zh-split,ko-split", "zh-split:text"},
		{"dies", "--case=ko-type,ja-type", "ko-type:died"},
		{"leaves the last letter", "--case=ko-delete", "ko-delete:text"},
		{"erases one column", "--case=ko-backspace", "ko-backspace:cursor"},
		{"cuts UTF-16 pairs", "--case=ja-rare-backspace", "ja-rare-backspace:text"},
		{"repeats its first row", "--case=ko-edge", "ko-edge:leftovers"},
		{"counts letters at the edge", "--case=ko-edge", "ko-edge:edge"},
		{"forgets the empty column", "--case=ko-edge-odd", "ko-edge-odd:edge"},
		{"lands inside a character", "--case=ko-left", "ko-left:cursor"},
		{"drops", "--case=zh-split,ko-split", "ko-split:text"},
		{"steps right by one", "--case=ko-left", "ko-left:cursor"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			t.Parallel()
			code, rep, raw := widecheck(t, c.mode, c.args)
			if code != 1 || !slices.Contains(failing(rep), c.want) {
				t.Errorf("exit %d, failing %v, want %s\n%s", code, failing(rep), c.want, raw)
			}
		})
	}
}

func TestSaysWhenItCannotTest(t *testing.T) {
	for mode, want := range map[string]string{
		"quits":  "ended by itself (exit status 3)",
		"cooked": "does not read single keys",
		"silent": "drew nothing",
		"deaf":   "did not appear",
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			code, rep, _ := widecheck(t, mode, "--start=1.5")
			if code != 2 || !strings.Contains(rep.Error, want) {
				t.Errorf("exit %d, %q", code, rep.Error)
			}
		})
	}
	if code, rep, _ := widecheck(t, "good", "--start=1.5", "--ready=nowhere"); code != 2 || !strings.Contains(rep.Error, `"nowhere" did not appear`) {
		t.Errorf("ready: exit %d, %q", code, rep.Error)
	}
}

// Ctrl-C must not leave the tested program behind.
func TestInterrupt(t *testing.T) {
	t.Parallel()
	for sig, code := range map[syscall.Signal]int{syscall.SIGINT: 130, syscall.SIGTERM: 143} {
		file := t.TempDir() + "/pid"
		c := exec.Command(os.Args[0], "main", "--", os.Args[0], "fake", "stubborn")
		c.Env = append(os.Environ(), "STUBBORN="+file)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		var pid int
		for range 100 {
			b, _ := os.ReadFile(file)
			if n, _ := fmt.Sscanf(string(b), "%d ", &pid); n == 1 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		c.Process.Signal(sig)
		c.Wait()
		if c.ProcessState.ExitCode() != code {
			t.Errorf("%v: exit %d, want %d", sig, c.ProcessState.ExitCode(), code)
		}
		time.Sleep(200 * time.Millisecond)
		if pid == 0 || syscall.Kill(pid, 0) == nil {
			t.Errorf("%v: the program %d is still there", sig, pid)
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// What a program or a case file contains must not command the terminal.
func TestControlCharacters(t *testing.T) {
	var b bytes.Buffer
	p := &printer{w: &b, color: true}
	p.line("%s %s", p.paint("31", "red"), clean("a\x1b[31mb\u009b2Jc\u0085\td\r"))
	if got := b.String(); got != "\x1b[31mred\x1b[0m a\ufffd[31mb\ufffd2Jc\ufffd\ufffdd\ufffd\n" {
		t.Errorf("%q", got)
	}
	b.Reset()
	p = &printer{w: &b, sample: map[string]string{}, shared: map[string]int{}}
	bad := "\x1b[31mred"
	p.result(check.Result{ID: bad, Text: bad, Status: check.Fail, Problem: "text", Did: bad, Expected: bad, Got: bad, Bug: bad, Before: []string{bad}, After: []string{bad}})
	p.untestable(bad, []string{bad}, []string{bad})
	run([]string{"--", bad}, &b, &b)
	run([]string{"--" + bad}, &b, &b)
	run([]string{"--case=" + bad, "--", "sh"}, &b, &b)
	run([]string{"--cases=" + bad, "--", "sh"}, &b, &b)
	if n := strings.Count(b.String(), "red"); n < 15 || strings.Contains(b.String(), "\x1b") {
		t.Errorf("%d %q", n, b.String())
	}
	b.Reset()
	printJSON(&b, "a\u009b2J\x7f\x1b한")
	var back string
	if json.Unmarshal(b.Bytes(), &back); back != "a\u009b2J\x7f\x1b한" || strings.ContainsAny(b.String(), "\u009b\x7f\x1b") {
		t.Errorf("%q", b.String())
	}
}

// A suggested command must survive being copied into a shell.
func TestSuggestions(t *testing.T) {
	args := []string{"sh", "-c", `echo "it's $HOME"; sleep 1`, "", "a=b", "한 글", "./x", "~", "*"}
	out, err := exec.Command("sh", "-c", "set -- "+shell(args)+`; for a in "$@"; do printf '%s\0' "$a"; done`).Output()
	if got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"); err != nil || !slices.Equal(got, args) {
		t.Errorf("%v: %q became %q", err, args, got)
	}
	var b bytes.Buffer
	p := &printer{w: &b}
	p.untestable("the program ended by itself (exit status 1)", nil, args)
	if strings.Contains(b.String(), "--before") || strings.Contains(b.String(), "screen") {
		t.Error(b.String())
	}
	b.Reset()
	p.untestable("the program drew nothing within 20s", []string{"menu"}, args)
	if !strings.Contains(b.String(), "--before 'i' -- "+shell(args)+"\n") || !strings.Contains(b.String(), "screen │menu") {
		t.Error(b.String())
	}
}

// The header, the rows, the summary and --list must agree.
func TestCounts(t *testing.T) {
	t.Parallel()
	var list, out, errs bytes.Buffer
	run([]string{"--list", "--lang=ja"}, &list, &errs)
	run([]string{"--lang=ja", "--", os.Args[0], "fake", "good"}, &out, &errs)
	n := strings.Count(list.String(), "\n")
	rows := 0
	for _, l := range strings.Split(out.String(), "\n") {
		if len(l) > 4 && slices.Contains([]string{"ok  ", "FAIL", "note", "-   "}, l[:4]) {
			rows++
		}
	}
	if rows != n || !strings.Contains(out.String(), fmt.Sprintf(" %d checks.", n)) {
		t.Errorf("%d listed, %d rows\n%s", n, rows, out.String())
	}
	if count(1, "note") != "1 note" || count(2, "note") != "2 notes" {
		t.Error("plural")
	}
}

func TestHostileOutput(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	run([]string{"--verbose", "--case=ko-type,ko-paste", "--", os.Args[0], "fake", "hostile"}, &out, &errs)
	_, rep, _ := widecheck(t, "hostile", "--case=ko-type,ko-paste")
	all := out.String() + strings.Join(rep.Screen, "\n")
	for _, r := range rep.Results { // decoded: in JSON text control characters are escaped
		all += r.Got + strings.Join(append(r.Before, r.After...), "\n")
	}
	if !strings.Contains(all, "dddd") {
		t.Fatalf("the screen is missing:\n%s", all)
	}
	for _, r := range all {
		if r < 0x20 && r != '\n' || r >= 0x7f && r < 0xa0 {
			t.Fatalf("control character %U from the program reached the report", r)
		}
	}
}

func TestTextOutput(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	raw := t.TempDir()
	if code := run([]string{"--case=ko-type,ja-type", "--save-raw", raw, "--", os.Args[0], "fake", "chars"}, &out, &errs); code != 1 {
		t.Fatal(code, errs.String())
	}
	for _, want := range []string{"FAIL  ko-type", "^ cursor", "^ expected", "Likely cause: The column is the number of characters", " 4 checks.",
		"FAIL  ko-type              한국어를  the cursor is in the wrong column; likely the same cause as ja-type\n",
		"2 failures share one likely cause, a guess from the numbers:\n  The column is", "Measure the display width", "2 failed, 0 notes, "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Error("color in output that is not a terminal")
	}
	if f, _ := filepath.Glob(raw + "/*-ko-type.raw"); len(f) < 2 {
		t.Error("raw output was not saved")
	}
}

func TestArguments(t *testing.T) {
	bad, worse := t.TempDir(), t.TempDir()
	os.WriteFile(bad+"/x.json", []byte(`{"id":"x","lang":"ko","check":"nope","text":"한글","why":"w","bug":"https://e"}`), 0o644)
	os.WriteFile(worse+"/x.json", []byte(`{"id":"x","lang":"ko","check":"type","text":"한\u001b[31m글","why":"w","bug":"https://e"}`), 0o644)
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"", 2, "widecheck types"},
		{"--help", 0, "Exit status"},
		{"--version", 0, version},
		{"--list --lang ja", 0, "ja-type"},
		{"--lang xx --list", 2, `unknown language "xx"`},
		{"--case ime-window --list", 0, "ime-window-menu"},
		{"--lang ime-window --list", 2, "unknown language"},
		{"--case nope --list", 2, `unknown case "nope"`},
		{"--size 5x5 -- cat", 2, "--size"},
		{"--start -1 -- cat", 2, "--start"},
		{`--before \q -- cat`, 2, "--before"},
		{"--nope", 2, "--help"},
		{"-- no-such-program-here", 2, "not found"},
		{"--list --cases " + bad, 2, `unknown check "nope"`},
		{"--list --cases " + worse, 2, "control characters"},
	} {
		var out bytes.Buffer
		if code := run(strings.Fields(c.args), &out, &out); code != c.code || !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: exit %d\n%s", c.args, code, out.String())
		}
	}
}

// The Action passes each input as one option, and only the command to a shell.
func TestAction(t *testing.T) {
	parts := strings.Split(string(action), "run: |\n")
	dir := t.TempDir()
	os.WriteFile(dir+"/widecheck", []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755)
	for _, x := range []struct {
		env  []string
		want string
	}{
		{nil, "--\nsh\n-c\ntop\n"},
		{[]string{`BEFORE=\r $(echo PWNED)`, "READY=Your  message", "LANGS=-- sh -c 'echo PWNED'", "VERBOSE=true"},
			"--before=\\r $(echo PWNED)\n--ready=Your  message\n--lang=-- sh -c 'echo PWNED'\n--verbose=true\n--\nsh\n-c\ntop\n"},
	} {
		c := exec.Command("bash", "-e", "-c", parts[len(parts)-1])
		c.Env = append(x.env, "RUNNER_TEMP="+dir, "COMMAND=top", "PATH="+os.Getenv("PATH"))
		if out, err := c.CombinedOutput(); err != nil || string(out) != x.want {
			t.Errorf("%v\n%s\nwant\n%s", err, out, x.want)
		}
	}
}
