# Known bugs, before and after the fix

Written by `go run ./cmd/survey history`. The list was fixed before the checks were written; see [how it was chosen](history-notes.md).

A bug is caught when a check fails on the old version and not on the fixed one.

| Program | Bug | Old | Fixed | Caught | Failing on the old version only |
|---|---|---|---|---|---|
| bubbles textinput | [The cursor column was the number of characters, not of columns.](https://github.com/charmbracelet/bubbles/pull/1087) | 2.2.1 | 2.2.2 | yes | ja-type, ko-type, zh-type, ja-commit and 24 more |
| bubbles textarea | [Delete removed one code point of a joined character.](https://github.com/charmbracelet/bubbles/pull/1067) | 2.2.1 | 2.2.2 | no |  |
| Bubble Tea renderer | [The renderer could loop forever on a wide character.](https://github.com/charmbracelet/ultraviolet/pull/109) | 2.0.5 | 2.0.6 | no |  |
| inquire | [Wrong cursor position when typing CJK characters.](https://github.com/mikaelmello/inquire/blob/main/CHANGELOG.md) | 0.7.5 | 0.8.1 | yes | ja-type, ko-type, zh-type, ja-commit and 22 more |
| Inquirer.js | [Rows were counted from the length of the string.](https://github.com/SBoudrias/Inquirer.js/pull/2438) | 12.1.0 | 12.1.1 | yes | ja-edge, ko-edge |
| pi editor, slash menu open | [The terminal cursor left the input while the slash menu was open.](https://github.com/earendil-works/pi/pull/5283) | 0.79.0 | 0.79.1 | yes | ime-window-menu |
| pi input, long text | [Scrolling counted characters; the program ended with an error.](https://github.com/earendil-works/pi/issues/1982) | 0.57.1 | 0.58.0 | yes | ja-edge, ko-edge-odd, ko-edge, zh-edge-odd |
| pi input, cursor | [The terminal cursor did not follow the text cursor.](https://github.com/earendil-works/pi/pull/719) | 0.46.0 | 0.47.0 | yes | ime-window (the fixed version still fails: ja-edge, ko-edge-odd, ko-edge, zh-edge-odd) |
| Textual Input | [The terminal cursor did not follow the text cursor.](https://github.com/Textualize/textual/pull/3408) | 0.38.1 | 0.39.0 | yes | ime-window (the fixed version still fails: ko-split, zh-split) |
| peterh/liner | [Wide characters were counted as one column.](https://github.com/peterh/liner/issues/42) | 101d00149fa2 | 1bb0d1c1a25e | yes | ko-rewrite, ja-backspace, ko-backspace, ko-laugh-backspace and 7 more (the fixed version still fails: zh-fullwidth-left, ja-edge, ko-edge-odd, ko-edge, zh-edge-odd) |
| AlecAivazis/survey | [Backspace and arrows moved one column over a wide character.](https://github.com/AlecAivazis/survey/issues/272) | 2.0.5 | 2.0.7 | yes | ko-rewrite, ja-backspace, ko-backspace, ko-laugh-backspace and 9 more |
| chzyer/readline | [The number of rows was wrong with a wide character at the end of a line.](https://github.com/chzyer/readline/pull/145) | f6d7a1f6fbf3 | 2972be24d48e | no | (the fixed version still fails: ja-left, ko-left, zh-fullwidth-left, zh-left, ko-insert, ko-mixed-insert, zh-insert, ko-delete, ko-word, ja-edge) |
| micro command bar | [Wide characters were drawn as @.](https://github.com/micro-editor/micro/pull/3919) | 2.0.14 | 2.0.15 | yes | ja-type, ko-type, zh-type, ja-commit and 20 more |
| gemini-cli word movement | [Option+Left jumped over a whole Chinese sentence.](https://github.com/google-gemini/gemini-cli/pull/14475) | 0.19.4 | 0.21.0 | no | (the fixed version still fails: ime-window) |

Caught: 10 of 14.
