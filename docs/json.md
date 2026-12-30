# JSON report

`widecheck --json -- your-program` prints one object. The schema number changes only when a field changes its meaning or goes away; new fields may appear at any time.

| Field | Meaning |
|---|---|
| `schema` | `1` |
| `widecheck` | version of widecheck |
| `command` | the program and its arguments |
| `columns`, `rows` | size of the terminal |
| `input` | where the text input was found: `row` and `column` start at 1; `cursor` is `terminal`, `drawn` (the program draws its own) or `none` |
| `error`, `screen` | only when the program could not be tested: the reason, and the rows that were on the screen |
| `results` | one object for each check, see below: first `ime-window` and `ime-window-menu` (the place of the terminal cursor; they always run), then the cases |
| `summary` | how many results have each status |
| `seconds` | how long the run took |

A result:

| Field | Meaning |
|---|---|
| `id`, `lang`, `check`, `text` | from the case file |
| `status` | `pass`, `fail`, `note` or `not_tested` |
| `problem` | `text` (wrong characters on the screen), `cursor` (wrong column), `leftovers` (the screen after deleting is not the one from before), `edge` (cursor wrong after passing the right edge), `died` (the program ended), `ime` (the terminal cursor is not at the text cursor) |
| `did` | the keys that led there |
| `expected`, `got` | in words |
| `expected_column`, `actual_column` | numbers, starting at 1; only for the problems `cursor` and `ime` |
| `likely_cause` | the known mistake that explains the result; missing for notes and for some programs that ended |
| `remark` | why a result is a note or was not tested |
| `not_tested` | parts that could not be judged although the case passed: `text`, `cursor`, `leftovers` (the screen after deleting; ASCII text did not bring the old screen back either) |
| `before`, `after` | rows of the screen before and after the last key, with marks below the cursor row |
| `why`, `bug` | from the case file |

`note` means: something differs, but it is not counted. Terminals disagree about the width of the text, or it did not happen again in a second run, or no known mistake explains the result. The program may change the text or move the cursor on purpose.

`not_tested` means: ASCII text of the same shape fails the same check in this program, or the program lacks the feature, or the text does not fit into the input, or a limit in bytes could explain what is missing.

Control characters that the program wrote are never copied into the report.

Exit status: `0` no failures, `1` at least one failure, `2` the program could not be tested or no case could be judged, `130` and `143` stopped by Ctrl-C or SIGTERM. The tested program is ended too.
