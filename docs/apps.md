# Popular programs

Written by `go run ./cmd/survey apps` on macOS (arm64), 80x24. The versions are the newest releases on 2026-12-30, except tmux and node, which are the ones installed on that machine. Each program gets 36 checks: 34 cases and two for the place of the terminal cursor.

Note: terminals disagree about the text, or the terminal cursor is one column beside the text cursor, or the problem did not happen again. Not tested: plain ASCII fails too, or the program lacks the feature. `docs/json.md` has the details.

| Program | Version | Passed | Failed | Notes | Not tested | Failing checks |
|---|---|---|---|---|---|---|
| [atuin](https://github.com/atuinsh/atuin) | 18.29.0 | 24 | 2 | 6 | 4 | ko-left, zh-fullwidth-left |
| [codex](https://github.com/openai/codex) | 0.180.0 | 33 | 0 | 2 | 1 |  |
| [create-next-app](https://github.com/vercel/next.js) | 16.5.3 | 15 | 13 | 5 | 3 | ja-rare-backspace, ja-left, ko-left, zh-fullwidth-left, zh-left, ko-insert, ko-mixed-insert, zh-insert, ko-delete, ja-edge, ko-edge-odd, ko-edge, zh-edge-odd |
| [create-vite](https://github.com/vitejs/vite) | 9.4.2 | 23 | 1 | 5 | 7 | ime-window |
| [crush](https://github.com/charmbracelet/crush) | 1.2.1 | 30 | 0 | 5 | 1 |  |
| [fish](https://github.com/fish-shell/fish-shell) | 4.10.0 | 31 | 0 | 5 | 0 |  |
| [fzf](https://github.com/junegunn/fzf) | 0.77.0 | 29 | 2 | 5 | 0 | ko-split, zh-split |
| [gemini-cli](https://github.com/google-gemini/gemini-cli) | 0.74.1 | 31 | 0 | 5 | 0 |  |
| [gum-input](https://github.com/charmbracelet/gum) | 2.0.2 | 29 | 0 | 7 | 0 |  |
| [helix](https://github.com/helix-editor/helix) | 25.07.1 | 33 | 0 | 3 | 0 |  |
| [ipython](https://github.com/ipython/ipython) | 9.19.1 | 31 | 0 | 5 | 0 |  |
| [lazygit](https://github.com/jesseduffield/lazygit) | 0.69.0 | 33 | 0 | 3 | 0 |  |
| [micro](https://github.com/micro-editor/micro) | 2.0.15 | 32 | 0 | 3 | 1 |  |
| [neovim](https://github.com/neovim/neovim) | 0.13.0 | 34 | 0 | 2 | 0 |  |
| [node-repl](https://github.com/nodejs/node) | 22.18.0 | 30 | 0 | 4 | 2 |  |
| [nushell](https://github.com/nushell/nushell) | 0.118.0 | 33 | 0 | 3 | 0 |  |
| [opencode](https://github.com/anomalyco/opencode) | 1.19.6 | 32 | 0 | 4 | 0 |  |
| [pi](https://github.com/earendil-works/pi) | 1.12.0 | 33 | 0 | 3 | 0 |  |
| [posting](https://github.com/darrenburns/posting) | 2.11.1 | 24 | 0 | 6 | 6 |  |
| [television](https://github.com/alexpasmantier/television) | 0.15.9 | 29 | 0 | 5 | 2 |  |
| [tmux-prompt](https://github.com/tmux/tmux) | 3.6b | 31 | 0 | 5 | 0 |  |

Separate scripts, without widecheck, gave the same findings in all four programs. For create-next-app it saw 😀 followed by the letter a become U+D83D, a, U+DE00: the emoji cut in half.

Outside the table: the sqlite3 that comes with macOS (3.54.0, with libedit) puts the cursor between the two columns of 다 when that is typed in front of other text. It moves back one column over a character that takes two. tmux shows the same place. `widecheck --case ko-delete -- /usr/bin/sqlite3`
