# widecheck

Run your terminal program through real Korean, Japanese and Chinese input and see exactly where the cursor, the columns or the characters break.

English | [한국어](docs/README.ko.md) | [日本語](docs/README.ja.md) | [简体中文](docs/README.zh-CN.md)

**What it cannot see:** the syllable you are still composing is drawn by your system and your terminal, not by the program. No test without a real screen can check it. widecheck checks what the program is responsible for: finished text, and the position of the terminal cursor, which is where terminals open the input method window.

![widecheck finds three problems in a small prompt program](docs/demo.svg)

<sub>A real run on a prompt built with survey 2.0.5. Its authors fixed these bugs in 2.0.7. Recorded with `go run ./cmd/demo`.</sub>

## Install

    go install github.com/lolpopach/widecheck@latest

Or take a binary for macOS or Linux from the releases page. There is no Windows version.

## Use

Put your command after `--`. widecheck starts it, finds the text input by typing a few letters, and runs 34 cases. It never presses Enter.

    widecheck -- ./my-app

If the input is not on the first screen, say which keys lead to it:

    widecheck --before 'i' -- nvim --clean -n

In CI, `--json` prints a [documented report](docs/json.md). Exit status 1 means failures, 2 means it could not test. As a GitHub Action:

```yaml
- uses: lolpopach/widecheck@v0.1.0
  with:
    command: ./my-app
```

## What it checks

Typing character by character, whole words in one write, characters cut between two reads, rewriting a syllable as phone keyboards do, paste, Backspace, Left, inserting, Delete, Ctrl-W, wrapping at the right edge and deleting back over it, and the place of the terminal cursor, also while a menu is open. Each [case](cases) is a small file with text a native speaker would type and a link to a real bug.

## How it avoids wrong accusations

- Every case first runs with plain ASCII letters in your program. What already fails there is reported as not tested.
- A failure must happen in three fresh processes and in two terminal models: one counts width by code point and keeps half-erased characters, as tmux does, the other counts whole [grapheme clusters](https://www.unicode.org/reports/tr29/), as Ghostty does.
- Where terminals disagree about the width of a text (some emoji, half-width kana with voice marks, decomposed Hangul, [ambiguous characters](https://www.unicode.org/reports/tr11/)), a difference is a note, never a failure.
- A program that answers too slowly is reported as not tested.

## Results

Newest releases on 2026-12-30, macOS, one command: `go run ./cmd/survey apps`. The full table is in [docs/apps.md](docs/apps.md).

APPS_TABLE

Does it find real bugs? Before writing the checks I listed 14 known, fixed bugs. HISTORY_SENTENCE

HISTORY_TABLE

The list was adjusted once and some rules changed along the way, so this is evidence, not a score. [What changed and why](docs/history-notes.md).

## Limits

- It knows the screen, not your program. A bug that only shows after Enter is not found.
- It needs one visible text input that echoes what is typed.
- It assumes a UTF-8 locale and tells programs that the terminal is `xterm-256color`.
- "Likely cause" is a guess from the numbers.
- A pass means that these 34 cases passed in these two models, not that every terminal is fine.

## Compared with

- [imetape](https://github.com/phamviet86/public-imetape) is the closest and came first. It types the same kind of input, for more languages and with many more texts, and checks whether the program received the right text. It does not look at the cursor or the columns. IMETAPE_SENTENCE Use both.
- [ucs-detect](https://github.com/jquast/ucs-detect) and [terminfo.dev](https://terminfo.dev) test terminals. widecheck tests the programs inside them.
- [tui-test](https://github.com/microsoft/tui-test) and similar libraries let you write your own terminal tests. They have no cases for these languages.

## About

Built with AI help (Claude), checked by comparing its terminal with xterm.js on 144 recorded sessions. It opens no network connection and collects nothing. Four Go libraries, for pseudo-terminals, Unicode and system calls. [Adding a case](CONTRIBUTING.md) is one small file. MIT license.
