// Survey installs programs into scratch folders and runs widecheck on them.
//
//	go run ./cmd/survey apps            the table of popular programs
//	go run ./cmd/survey history         old and fixed versions of known bugs
//	go run ./cmd/survey -only fzf apps  one of them
//
// Results stay in .work/results, the bytes each program wrote in .work/raw; the
// programs are deleted after their test. Programs get an empty HOME inside .work/ and none of your environment.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lolpopach/widecheck/internal/check"
)

type entry struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Old     string            `json:"old"`
	New     string            `json:"new"`
	URL     string            `json:"url"`
	Bug     string            `json:"bug"`
	What    string            `json:"what"`
	Install string            `json:"install"` // shell; $W is the work folder, $V the version, $R this repository
	Command []string          `json:"command"`
	Before  string            `json:"before"`
	Ready   string            `json:"ready"`
	Env     map[string]string `json:"env"`
	Files   map[string]string `json:"files"` // written into the work folder

	id string
}

type job struct {
	e       entry
	version string
	dir     string // work folder
	report  check.Report
	err     error
}

var root, work string

func main() {
	log.SetFlags(0)
	only := flag.String("only", "", "names, separated by commas")
	keep := flag.Bool("keep", false, "do not delete the programs afterwards")
	installOnly := flag.Bool("install", false, "install, keep and stop")
	parallel := flag.Int("parallel", 1, "programs handled at the same time")
	flag.Parse()
	if flag.NArg() != 1 || (flag.Arg(0) != "apps" && flag.Arg(0) != "history") {
		log.Fatal("usage: go run ./cmd/survey [-only NAME,NAME] [-keep] [-install] apps|history")
	}
	kind := flag.Arg(0)
	root, _ = os.Getwd()
	work = filepath.Join(root, ".work")
	if err := os.MkdirAll(filepath.Join(work, "results"), 0o755); err != nil {
		log.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(work, "widecheck"), ".").CombinedOutput(); err != nil {
		log.Fatalf("%s%v (run this from the repository root)", out, err)
	}
	var jobs []*job
	files, _ := filepath.Glob(filepath.Join(root, kind, "*.json"))
	for _, f := range files {
		var e entry
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&e); err != nil {
			log.Fatalf("%s: %v", f, err)
		}
		e.id = strings.TrimSuffix(filepath.Base(f), ".json")
		for _, v := range []string{e.Version, e.Old, e.New} {
			if v != "" {
				jobs = append(jobs, &job{e: e, version: v, dir: filepath.Join(work, e.id+"-"+v)})
			}
		}
	}
	// Each program is installed, tested and deleted before the next one starts,
	// so that the disk holds few of them at a time.
	todo := make(chan *job)
	done := make(chan bool)
	for range *parallel {
		go func() {
			for j := range todo {
				j.do(*installOnly, *keep)
			}
			done <- true
		}()
	}
	stop := watchDisk()
	for _, j := range jobs {
		if *only == "" || slices.Contains(strings.Split(*only, ","), j.e.id) {
			todo <- j
		}
	}
	close(todo)
	for range *parallel {
		<-done
	}
	if !*keep && !*installOnly {
		remove(filepath.Join(work, "cache"))
	}
	log.Printf("peak size of .work: %d MB", stop())
	if *installOnly {
		return
	}
	for _, j := range jobs {
		j.load()
	}
	var b strings.Builder
	if kind == "apps" {
		appTable(&b, jobs)
	} else {
		historyTable(&b, jobs)
	}
	file := filepath.Join(root, "docs", kind+".md")
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Println("wrote", file)
}

func (j *job) do(installOnly, keep bool) {
	err := j.install()
	if err == nil && !installOnly {
		j.test()
		err = j.load()
	}
	if err != nil {
		log.Printf("%-22s %-14s %v", j.e.id, j.version, err)
	} else if !installOnly {
		s := j.report.Summary
		log.Printf("%-22s %-14s %d passed, %d failed, %d notes, %d not tested, %.0f s", j.e.id, j.version, s[check.Pass], s[check.Fail], s[check.Note], s[check.Skip], j.report.Duration)
	}
	if !keep && !installOnly {
		remove(j.dir)
	}
}

// remove deletes a folder of ours; Go makes its module folders read-only.
func remove(dir string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o755)
		}
		return nil
	})
	if err := os.RemoveAll(dir); err != nil {
		log.Println(err)
	}
}

// watchDisk measures the work folder every few seconds; the returned function
// stops it and gives the largest size seen, in MB.
func watchDisk() func() int64 {
	quit, peak := make(chan bool), int64(0)
	go func() {
		for {
			var n int64
			filepath.WalkDir(work, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if i, err := d.Info(); err == nil {
						n += i.Size()
					}
				}
				return nil
			})
			peak = max(peak, n)
			select {
			case <-quit:
				quit <- true
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
	return func() int64 { quit <- true; <-quit; return peak >> 20 }
}

func (j *job) result() string { return filepath.Join(work, "results", j.e.id+"-"+j.version+".json") }

// load reads the saved result, so that the tables can be written again after a
// single program was tested.
func (j *job) load() error {
	b, err := os.ReadFile(j.result())
	if err != nil {
		j.err = fmt.Errorf("not run")
		return j.err
	}
	j.err = json.Unmarshal(b, &j.report)
	if j.err == nil && j.report.Error != "" {
		j.err = fmt.Errorf("could not test: %s", j.report.Error)
	}
	return j.err
}

func (j *job) expand(s string) string {
	return strings.NewReplacer("$W", j.dir, "$V", j.version, "$R", root).Replace(s)
}

// env is all a program gets from this machine.
func (j *job) env(install bool) []string {
	e := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(j.dir, "home"), "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8", "TMPDIR=" + filepath.Join(j.dir, "tmp"), "SHELL=/bin/sh"}
	if install {
		mod, _ := exec.Command("go", "env", "GOMODCACHE", "GOCACHE").Output()
		m := strings.Fields(string(mod))
		home, _ := os.UserHomeDir()
		return append(e, "GOMODCACHE="+m[0], "GOCACHE="+m[1], "GOFLAGS=-mod=mod", "npm_config_cache="+filepath.Join(work, "cache", "npm"), "npm_config_audit=false", "npm_config_fund=false",
			"UV_CACHE_DIR="+filepath.Join(work, "cache", "uv"), "CARGO_HOME="+filepath.Join(work, "cache", "cargo"), "RUSTUP_HOME="+filepath.Join(home, ".rustup"), "W="+j.dir, "V="+j.version, "R="+root)
	}
	for k, v := range j.e.Env {
		e = append(e, k+"="+j.expand(v))
	}
	return e
}

func (j *job) install() error {
	stamp := filepath.Join(j.dir, ".installed")
	if old, err := os.ReadFile(stamp); err == nil && string(old) == j.e.Install {
		return j.writeFiles()
	}
	remove(j.dir)
	for _, d := range []string{"home/run", "tmp"} {
		if err := os.MkdirAll(filepath.Join(j.dir, d), 0o755); err != nil {
			return err
		}
	}
	if err := j.writeFiles(); err != nil {
		return err
	}
	c := exec.Command("bash", "-eo", "pipefail", "-c", j.e.Install)
	c.Dir, c.Env = j.dir, j.env(true)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v\n%s", err, out[max(0, len(out)-800):])
	}
	log.Printf("%-22s %-14s installed", j.e.id, j.version)
	return os.WriteFile(stamp, []byte(j.e.Install), 0o644)
}

func (j *job) writeFiles() error {
	for name, text := range j.e.Files {
		f := filepath.Join(j.dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f, []byte(j.expand(text)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (j *job) args() []string {
	a := []string{}
	if j.e.Before != "" {
		q := fmt.Sprintf("%q", j.e.Before)
		a = append(a, "--before", q[1:len(q)-1])
	}
	if j.e.Ready != "" {
		a = append(a, "--ready", j.e.Ready)
	}
	a = append(a, "--")
	for _, c := range j.e.Command {
		a = append(a, j.expand(c))
	}
	return a
}

func (j *job) test() {
	raw := filepath.Join(work, "raw", j.e.id+"-"+j.version)
	os.RemoveAll(raw)
	os.Remove(j.result())
	c := exec.Command(filepath.Join(work, "widecheck"), append([]string{"--json", "--jobs", "2", "--start", "40", "--save-raw", raw}, j.args()...)...)
	c.Dir, c.Env = filepath.Join(j.dir, "home", "run"), j.env(false)
	var out, errs bytes.Buffer
	c.Stdout, c.Stderr = &out, &errs
	t := time.AfterFunc(10*time.Minute, func() { c.Process.Kill() })
	err := c.Run() // the exit status repeats what the report says
	t.Stop()
	b := bytes.ReplaceAll(out.Bytes(), []byte(j.dir), []byte("$W"))
	if len(b) == 0 {
		log.Printf("%s: no report: %v %s", j.e.id, err, errs.String())
	} else if err := os.WriteFile(j.result(), b, 0o644); err != nil {
		log.Println(err)
	}
}

func (j *job) failed() []string {
	var out []string
	for _, r := range j.report.Results {
		if r.Status == check.Fail {
			out = append(out, r.ID)
		}
	}
	return out
}

func historyTable(w io.Writer, jobs []*job) {
	fmt.Fprint(w, "# Known bugs, before and after the fix\n\nWritten by `go run ./cmd/survey history`. The list was fixed before the checks were written; see [how it was chosen](history-notes.md).\n\nA bug is caught when a check fails on the old version and not on the fixed one.\n\n")
	fmt.Fprint(w, "| Program | Bug | Old | Fixed | Caught | Failing on the old version only |\n|---|---|---|---|---|---|\n")
	caught := 0
	for i := 0; i+1 < len(jobs); i += 2 {
		a, b := jobs[i], jobs[i+1]
		fmt.Fprintf(w, "| %s | [%s](%s) | %s | %s | ", a.e.Name, a.e.What, a.e.Bug, a.version, b.version)
		if a.err != nil || b.err != nil {
			fmt.Fprint(w, "could not run | |\n")
			continue
		}
		bad := b.failed()
		diff := slices.DeleteFunc(a.failed(), func(s string) bool { return slices.Contains(bad, s) })
		verdict := "no"
		if len(diff) > 0 {
			verdict = "yes"
			caught++
		}
		list := strings.Join(diff[:min(4, len(diff))], ", ")
		if len(diff) > 4 {
			list += fmt.Sprintf(" and %d more", len(diff)-4)
		}
		if len(bad) > 0 {
			list += fmt.Sprintf(" (the fixed version still fails: %s)", strings.Join(bad, ", "))
		}
		fmt.Fprintf(w, "%s | %s |\n", verdict, strings.TrimSpace(list))
	}
	fmt.Fprintf(w, "\nCaught: %d of %d.\n", caught, len(jobs)/2)
}

func appTable(w io.Writer, jobs []*job) {
	fmt.Fprint(w, "# Popular programs\n\nWritten by `go run ./cmd/survey apps` on macOS (arm64), 80x24. The versions are the newest releases on 2026-12-30, except tmux and node, which are the ones installed on that machine. Each program gets 36 checks: 34 cases and two for the place of the terminal cursor.\n\nNote: terminals disagree about the text, or the terminal cursor is one column beside the text cursor, or the problem did not happen again. Not tested: plain ASCII fails too, or the program lacks the feature. `docs/json.md` has the details.\n\n")
	fmt.Fprint(w, "| Program | Version | Passed | Failed | Notes | Not tested | Failing checks |\n|---|---|---|---|---|---|---|\n")
	for _, j := range jobs {
		if j.err != nil {
			fmt.Fprintf(w, "| [%s](%s) | %s | | | | | could not test: %s |\n", j.e.id, j.e.URL, j.version, strings.SplitN(strings.TrimPrefix(j.err.Error(), "could not test: "), "\n", 2)[0])
			continue
		}
		s := j.report.Summary
		fmt.Fprintf(w, "| [%s](%s) | %s | %d | %d | %d | %d | %s |\n", j.e.id, j.e.URL, j.version, s[check.Pass], s[check.Fail], s[check.Note], s[check.Skip], strings.Join(j.failed(), ", "))
	}
	fmt.Fprint(w, "\nSeparate scripts, without widecheck, gave the same findings in all four programs. For create-next-app it saw 😀 followed by the letter a become U+D83D, a, U+DE00: the emoji cut in half.\n\nOutside the table: the sqlite3 that comes with macOS (3.54.0, with libedit) puts the cursor between the two columns of 다 when that is typed in front of other text. It moves back one column over a character that takes two. tmux shows the same place. `widecheck --case ko-delete -- /usr/bin/sqlite3`\n")
}
