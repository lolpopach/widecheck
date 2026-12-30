# How the list of known bugs was chosen

The 14 bugs in [history.md](history.md) were written down on 2026-12-30, before the first check existed. The rule: a merged fix for a problem with wide characters or an input method, visible in a text input, both versions installable on macOS (arm64) without signing in, at most three from one project. Two misses were predicted in advance: bubbles textarea and gemini-cli.

Some things changed after the list was written. They matter when you judge the result.

- **inquire** uses 0.8.1, because 0.8.0 was withdrawn from crates.io.
- **survey** first pointed to a fix that was reverted on the day it was merged. widecheck reported the "fixed" version as still broken, and it was: its input code was the same as before. The pair was replaced with the versions around the real fix. Without this pair the result would be 8 of 13.
- **liner** and **readline** compare commits, because the projects have no release at that point. **gemini-cli** uses 0.21.0, because 0.20.0 sits on a release branch.
- Rules of the checker changed while some of these programs were already running through it: differences in decomposed Hangul (NFD) became notes, a terminal cursor one column away from the text cursor became a note, and a wrong screen counts only if it is still wrong after 1.2 seconds. The edge check was wrong at first and was rewritten twice. After an outside review found correct programs that it blamed, more rules were added and everything was run again: it stayed at 10 of 14. A later review found more of them, and since then a failure needs a known mistake that explains it. That cost one catch, micro 2.0.14: it drew `@` in place of every wide character, which is now a note, because a program may replace characters on purpose. So 9 of 14.

So this list is evidence that widecheck finds bugs of this kind. It is not an unbiased estimate of how many it finds.

Programs that are libraries are tested through a very small program around them. Its source is in `history/hosts/`.

## Fixed versions that still fail

Five fixed versions fail other checks. Each was replayed in xterm.js 6.0.0 and is visible there too: pi 0.47.0 ends on a long line (fixed later, in 0.58.0), Textual 0.39.0 stops accepting input after a character whose bytes arrive in two reads (posting, which uses a current Textual, passes this check), liner prints the prompt again after wide text passes the edge, readline moves half a character with Left, inquire 0.8.1 forgets the empty column that a wide character leaves at the end of a row. gemini-cli 0.21.0 also leaves the terminal cursor at the bottom of the screen, but not in the same row each time, so it is reported as a note. These are old versions. This says nothing about the current ones.

## imetape

[imetape](https://github.com/phamviet86/public-imetape), commit 036b406, all its Korean, Japanese and Chinese texts, on the old versions that widecheck caught at the time (with micro):

    imetape run --family korean --family japanese --family chinese --stable 0.6 --timeout 1.5 … -- program

The text was read from the screen (`--screen-regex … --submit none`) or, where the test program prints the answer, from its output (`--expect-regex`).

| Old version | Result of imetape |
|---|---|
| bubbles textinput, inquire, Inquirer.js, pi editor, pi input (both), liner, survey | all text came back correct |
| Textual | partly untested: the program stopped reading its input |
| micro | not run: its input needs a key press first |

These answers are right for the texts it types. imetape asks whether the program received the right text, widecheck asks whether the cursor and the screen are right.
