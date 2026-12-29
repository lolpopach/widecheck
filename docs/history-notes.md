# How the list of known bugs was chosen

The 14 bugs in [history.md](history.md) were written down on 2026-12-30, before the first check existed. The rule: a merged fix for a problem with wide characters or an input method, visible in a text input, both versions installable on macOS (arm64) without signing in, at most three from one project. Two misses were predicted in advance: 2 and 14.

Some things changed after the list was written. They matter when you judge the result.

- **4** uses inquire 0.8.1, because 0.8.0 was withdrawn from crates.io.
- **11** first pointed to a fix that was reverted on the day it was merged. widecheck reported the "fixed" version as still broken, and it was: its input code was the same as before. The pair was replaced with the versions around the real fix. Without this pair the score has one less on both sides.
- **10** and **12** compare commits, because the projects have no release at that point. **14** uses 0.21.0, because 0.20.0 sits on a release branch.
- Rules of the checker changed while some of these programs were already running through it: differences in decomposed Hangul (NFD) became notes, a terminal cursor one column away from the text cursor became a note, and a wrong screen counts only if it is still wrong after 1.2 seconds. The edge check was wrong at first and was rewritten twice.

So this list is evidence that widecheck finds bugs of this kind. It is not an unbiased estimate of how many it finds.

Programs that are libraries are tested through a very small program around them. Its source is in `history/hosts/`.
