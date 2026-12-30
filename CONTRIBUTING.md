# Contributing

## A good first change: one case

A case is a small JSON file. Copy one, for example `cases/ko-type.json`:

```json
{
  "id": "ko-type",
  "lang": "ko",
  "check": "type",
  "text": "한국어를",
  "why": "Every Hangul syllable takes two columns. A program that counts characters puts the cursor in the middle of the word.",
  "bug": "https://github.com/charmbracelet/bubbles/issues/906"
}
```

- `id` is the file name. `lang` is `ko`, `ja`, `zh` or `any`.
- `check` is one of `type`, `commit`, `split`, `rewrite`, `paste`, `backspace`, `left`, `insert`, `delete`, `word`, `edge`. They are defined in `internal/check/steps.go`.
- `text` is something people really type. Keep it under 20 columns.
- `why` says in one or two sentences what goes wrong. `bug` links to a real report.
- Add `"disputed": true` if terminals disagree about the width of the text. Problems with it are then notes, never failures.

Try it on a program that has the bug and on one that has not:

    go run . --case your-id -- your-program

Most wanted: cases written by native speakers of Japanese and Chinese.

## Another small change: one program

Add `apps/NAME.json` with a pinned version, an install command and the command to run, then:

    go run ./cmd/survey -only NAME apps

Each program is installed into `.work/`, tested, and deleted. The largest folder was 518 MB and the package caches grew to 951 MB, so keep about 1.5 GB free for a full run (the sum of the two, not a measured peak). A full run takes about an hour for the programs or for the known bugs. Run it on a quiet machine.

Before a failure is listed, run it three times with `--jobs 1`, open the raw output in `.work/raw` and look at the screen yourself. One wrong accusation costs more than ten missed bugs.

## Everything else

    go vet ./... && go test ./...

A failure must name the mistake that explains it (`cause` in `internal/check/run.go`, `edgeCause` in `edge.go`). What a correct program could do on purpose is a note. Add such a program to `designs_test.go`.

The tests take about three minutes, mostly waiting for programs to redraw. One of them keeps the processors busy for a while on purpose.

If a test result looks wrong to you, that is a bug in widecheck. Please open an issue with the command and the output of `--save-raw`.
