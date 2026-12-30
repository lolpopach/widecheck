# widecheck

Run your terminal program through real Korean, Japanese and Chinese input and see exactly where the cursor, the columns or the characters break.

English | [한국어](docs/README.ko.md) | [日本語](docs/README.ja.md) | [简体中文](docs/README.zh-CN.md)

**What it cannot see:** the syllable you are still composing is drawn by your system and your terminal, not by the program. No test without a real screen can check it. widecheck checks what the program is responsible for: finished text, and the position of the terminal cursor, which is where terminals open the input method window.

![widecheck finds two problems in a small prompt program](docs/demo.svg)

<sub>A real run on a prompt built with survey 2.0.5. Its authors fixed these bugs in 2.0.7. Recorded with `go run ./cmd/demo`.</sub>

## Install

    go install github.com/lolpopach/widecheck@latest

Or build it (Go 1.26). Binaries for macOS and Linux and the tag `v0.1.0` below come with the first release, which **is not out yet**:

    git clone https://github.com/lolpopach/widecheck && cd widecheck
    go build . && go test ./...

There is no Windows version.

## Use

Put your command after `--`. widecheck starts it, finds the text input by typing a few letters, and runs 36 checks: 34 cases and two checks of the terminal cursor. It never presses Enter. A run usually takes about a minute, longer if many checks fail; results appear as they finish.

    widecheck -- ./my-app

If the input is not on the first screen, say which keys lead to it:

    widecheck --before 'i' -- nvim --clean -n

In CI, `--json` prints a [documented report](docs/json.md). Exit status 1 means failures, 2 means it could not test. As a GitHub Action:

```yaml
- uses: lolpopach/widecheck@v0.1.0
  with:
    command: ./my-app
```

The options `before`, `ready`, `start`, `lang`, `case`, `cases`, `size`, `jobs` and `verbose` are inputs too. A shell runs `command`. Do not build it from pull request titles, branch names or other text that strangers can write.

## What it checks

Typing character by character, whole words in one write, characters cut between two reads, rewriting a syllable as phone keyboards do, paste, Backspace, Left and Right, inserting, Delete, Ctrl-W, wrapping at the right edge and deleting back over it, and the place of the terminal cursor, also while a menu is open. Each [case](cases) is a small file with text people really type and a link to a real bug.

## How it avoids wrong accusations

- Every case first runs with ASCII text of the same shape in your program: as many characters, capital letters where the text has them, and as many bytes when that could matter. What already fails there is reported as not tested.
- A failure needs evidence of a mistake with widths or characters: the cursor stands at the number of characters, bytes or UTF-16 units, or between the two columns of a character; a character is cut; part of a deleted one stays; the text is printed twice; the program ends. Text that is complete but different (small letters, a placeholder, a suggestion) is a note, because the program may mean it.
- A failure must happen again in the same way in a second fresh process, and also show up in a third one with a different terminal model. One model follows tmux and counts width by code point; the other counts whole [grapheme clusters](https://www.unicode.org/reports/tr29/), as Ghostty does.
- Where terminals disagree about the width of a text (some emoji, half-width kana with voice marks, decomposed Hangul, [ambiguous characters](https://www.unicode.org/reports/tr11/)), a difference is a note, never a failure.
- When a difference has another possible explanation, such as an input limited to a number of bytes, it is not counted. Missing a bug is better than blaming a correct program. The tests hold 47 correct programs of unusual design; earlier versions blamed 32 of them.
- A program that answers too slowly is reported as not tested.

## Results

Newest releases on 2026-12-30 (tmux and node: the versions on that Mac), macOS, one command: `go run ./cmd/survey apps`. The full table is in [docs/apps.md](docs/apps.md).

No failures in 17 of 21: codex, crush, fish, gemini-cli, gum, helix, ipython, lazygit, micro, neovim, node, nushell, opencode, pi, posting, television, tmux. In six of them one to six checks could not be tested (six in posting, for example); the table counts them. The other four:

| Program | What breaks |
|---|---|
| atuin 18.29.0 | Right can close the search in the middle of the text. It compares a position in bytes with a width in columns, and the two are equal after two of three Korean characters. With four they never are, so it depends on the length of the word. |
| create-next-app 16.5.3 | Three problems in its prompt library, prompts 2.4.2. Left moves the cursor one column over characters that take two. Typing after 𠮷 or an emoji cuts that character in half. When wide text passes the right edge, every key prints the prompt again ([reported in 2022](https://github.com/terkelg/prompts/issues/373)). |
| create-vite 9.4.2 | Its prompt library, clack, leaves the hidden terminal cursor two rows below the text, so an input method window would open there. |
| fzf 0.77.0 | It closes if the bytes of one character arrive in two reads. This needs a gap inside the character (0.5 ms was enough), so you would hardly see it on a local terminal. |

Each was confirmed in three more runs, by replaying the raw output in xterm.js, in the source code, and by a separate script that does not use widecheck.

Does it find real bugs? 14 known, fixed bugs were listed before the checks were written. widecheck finds 9 of them in the old version, and not in the fixed one. It misses 5. Five of the fixed versions still fail other checks; those failures are visible in xterm.js too ([full table](docs/history.md), `go run ./cmd/survey history`).

| Program | Bug | Found |
|---|---|---|
| bubbles textinput 2.2.1 | [cursor column counted characters](https://github.com/charmbracelet/bubbles/pull/1087) | yes |
| inquire 0.7.5 | [wrong cursor position](https://github.com/mikaelmello/inquire/blob/main/CHANGELOG.md) | yes |
| Inquirer.js 12.1.0 | [rows counted from the string length](https://github.com/SBoudrias/Inquirer.js/pull/2438) | yes |
| pi editor 0.79.0 | [terminal cursor lost while a menu is open](https://github.com/earendil-works/pi/pull/5283) | yes |
| pi input 0.57.1 | [program ends on a long line](https://github.com/earendil-works/pi/issues/1982) | yes |
| pi input 0.46.0 | [terminal cursor not at the text](https://github.com/earendil-works/pi/pull/719) | yes |
| Textual 0.38.1 | [terminal cursor not at the text](https://github.com/Textualize/textual/pull/3408) | yes |
| liner, before #43 | [wide characters counted as one column](https://github.com/peterh/liner/issues/42) | yes |
| survey 2.0.5 | [Backspace and arrows off by one column](https://github.com/AlecAivazis/survey/issues/272) | yes |
| micro 2.0.14 | [wide characters drawn as `@`](https://github.com/micro-editor/micro/pull/3919) | **no**, only a note: a program may replace characters on purpose |
| bubbles textarea 2.2.1 | [Delete removed part of a joined character](https://github.com/charmbracelet/bubbles/pull/1067) | **no**, terminals disagree about such text |
| Bubble Tea 2.0.5 | [renderer could loop forever](https://github.com/charmbracelet/ultraviolet/pull/109) | **no**, never triggered |
| readline (chzyer), before #145 | [wrong number of rows](https://github.com/chzyer/readline/pull/145) | **no**, it reports another bug that both versions have |
| gemini-cli 0.19.4 | [word movement jumped over a sentence](https://github.com/google-gemini/gemini-cli/pull/14475) | **no**, word movement with arrows is not checked |

The list was adjusted once and some rules changed along the way, so this is evidence, not a score. [What changed and why](docs/history-notes.md).

## Limits

- It knows the screen, not your program. A bug that only shows after Enter is not found.
- It needs one visible text input that echoes what is typed.
- Not checked: Home and End, Ctrl-A, E, K and U, Up and Down in several rows, a long paste that wraps, Ctrl-W in text without spaces.
- It ends the program without saving. An editor may then leave a recovery file with the test text in the current folder, as pico does, so run editors in an empty folder.
- Left or Right that passes several wide characters at once is a note, because some editors move by words. So is a program that draws other characters in place of wide ones.
- If a program draws its own cursor and leaves the real one elsewhere, a wrong column of the drawn cursor is only a note. Where the real cursor is left is still checked.
- An input that cuts long text at a number of bytes is "not tested", even when it cuts a character in half.
- If the program starts others that leave its process group (`setsid`), those keep running after the test.
- It assumes a UTF-8 locale and tells programs that the terminal is `xterm-256color`.
- "Likely cause" is a guess from the numbers.
- A pass means that these 36 checks passed in these two models, not that every terminal is fine.

## Compared with

- [imetape](https://github.com/phamviet86/public-imetape) is the closest and came first. It checks that the program received the right text, for more languages and with many more texts. widecheck checks that the screen and the cursor are right. Use both.
- [ucs-detect](https://github.com/jquast/ucs-detect) and [terminfo.dev](https://terminfo.dev) test terminals. widecheck tests the programs inside them.
- [tui-test](https://github.com/microsoft/tui-test) and [tuitest](https://pkg.go.dev/github.com/Gaurav-Gosain/tuitest) run a program in a terminal and let you write your own tests for its screen. [teatest](https://pkg.go.dev/github.com/charmbracelet/x/exp/teatest) tests Bubble Tea models from Go code. With all three, you decide what to type and what is right; widecheck brings both for these languages.

## About

Code, tests and texts were written with Claude, an AI. Every failure in the first table above was also confirmed in the raw output, in xterm.js and in the program's source. The built-in terminal is compared with xterm.js on 144 recorded sessions, and with xterm.js and tmux on 52 short sequences. It opens no network connection and collects nothing. Four Go libraries, for pseudo-terminals, Unicode and system calls. [Adding a case](CONTRIBUTING.md) is one small file. MIT license.
