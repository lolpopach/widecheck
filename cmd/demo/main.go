// Demo runs a command in a pseudo-terminal and writes its output as an animated
// SVG, each line at the moment it really appeared.
//
//	go run ./cmd/demo -title 'widecheck -- ./app' docs/demo.svg widecheck -- ./app
package main

import (
	"bufio"
	"flag"
	"fmt"
	"html"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/lolpopach/widecheck/internal/term"
)

const (
	charW, lineH = 8.0, 18.0
	cols         = 108
)

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

var colors = map[string]string{"32": "#7ec98f", "33": "#e2c06a", "1;31": "#ff7b72", "2": "#8b949e", "0": "#e6edf3", "": "#e6edf3"}

func main() {
	title := flag.String("title", "", "the command line to show")
	limit := flag.Int("lines", 40, "stop after this many lines")
	flag.Parse()
	cmd := exec.Command(flag.Arg(1), flag.Args()[2:]...)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: 50})
	if err != nil {
		log.Fatal(err)
	}
	var b strings.Builder
	begin, n := time.Now(), 0
	row := func(at time.Duration, line string) {
		n++
		fmt.Fprintf(&b, "<g class=\"l\" style=\"animation-delay:%.2fs\">", at.Seconds())
		x, fill := 0, colors["0"]
		text := func(s string) {
			run, from := "", x
			flush := func() {
				if strings.TrimSpace(run) != "" {
					fmt.Fprintf(&b, "<text x=\"%.0f\" y=\"%.0f\" fill=\"%s\">%s</text>", 16+float64(from)*charW, 36+float64(n)*lineH, fill, html.EscapeString(run))
				}
				run, from = "", x
			}
			for _, c := range term.Clusters(s) {
				w := term.Cluster.Width(c)
				if x+w > cols {
					break
				}
				if w != 1 || c == "│" { // the font decides how wide these are: place each one
					flush()
					run, x = c, x+w
					flush()
					continue
				}
				run, x = run+c, x+w
			}
			flush()
		}
		for line != "" {
			m := sgr.FindStringSubmatchIndex(line)
			if m == nil {
				text(line)
				break
			}
			text(line[:m[0]])
			fill = colors[line[m[2]:m[3]]]
			line = line[m[1]:]
		}
		b.WriteString("</g>\n")
	}
	row(0, "$ "+*title)
	in := bufio.NewScanner(f)
	for in.Scan() && n < *limit {
		row(time.Since(begin)+600*time.Millisecond, strings.TrimRight(in.Text(), "\r"))
	}
	cmd.Process.Signal(os.Interrupt)
	h := 36 + float64(n+1)*lineH
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" font-family="ui-monospace,SFMono-Regular,Menlo,Consolas,'Noto Sans Mono CJK KR',monospace" font-size="13.3">
<title>Recording of %s</title>
<style>text{white-space:pre}.l{animation:a .01s both}@keyframes a{from{opacity:0}to{opacity:1}}@media(prefers-reduced-motion:reduce){.l{animation:none}}</style>
<rect width="100%%" height="100%%" rx="8" fill="#0d1117"/>
<circle cx="20" cy="18" r="5" fill="#30363d"/><circle cx="36" cy="18" r="5" fill="#30363d"/><circle cx="52" cy="18" r="5" fill="#30363d"/>
%s</svg>
`, 32+cols*charW, h, html.EscapeString(*title), b.String())
	if err := os.WriteFile(flag.Arg(0), []byte(svg), 0o644); err != nil {
		log.Fatal(err)
	}
}
