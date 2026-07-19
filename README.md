# htf — how the f\*ck do i…

A personal CLI pattern toolkit. Save commands you never remember, tag and
describe them, then fuzzy-search them in a TUI when you inevitably forget.

## Install

```sh
make build        # go build -tags sqlite_fts5 -o htf .
mv htf ~/bin/     # or wherever
```

Requires cgo for `mattn/go-sqlite3` (works out of the box on macOS).
The `sqlite_fts5` build tag compiles in full-text search; without it,
htf still works — the fts search mode and `htf search` just fall back
to fuzzy matching, and the database upgrades itself with the FTS index
the first time an FTS-enabled build opens it.

## Usage

### Quick add from the shell

```sh
htf add "tar -xzvf archive.tar.gz" -d "extract gzipped tarball" -t tar,compression
```

Quote the command so its flags aren't parsed by htf itself.

### Placeholders

Save commands as templates and htf will prompt for the blanks when you
select them, with a live preview:

```sh
htf add "kubectl logs -n {{namespace:default}} {{pod}} --tail {{lines:100}}"
```

`{{name}}` is a blank, `{{name:default}}` pre-fills it, and repeated
names are filled once and substituted everywhere.

### Other subcommands

```sh
htf search "extract tarball" -n 1    # non-interactive; FTS when available
htf list                             # TSV dump: id, command, tags, description
htf export > patterns.json           # backup / sync
htf import patterns.json             # merge (skips exact duplicates)
```

### TUI

```sh
htf
```

Opens in **view** mode: type to search across command, description, and
tags; matched characters in the command are highlighted. Two search
modes, toggled with `ctrl+f`: **fuzzy** (fzf-style, great for typing
fragments like `gitlog`) and **fts** (FTS5 bm25 word/phrase ranking,
better for searching descriptions — "extract tarball"). The help bar at
the bottom always reflects the current screen.

Ordering when the query is empty is recency-of-use: patterns you select
bubble to the top, shell-history style.

| Key            | Action                                        |
| -------------- | --------------------------------------------- |
| type           | fuzzy search                                  |
| ↑/↓, ctrl+p/n  | move cursor                                   |
| enter          | select — prints the command to stdout on exit; opens the fill screen for templates |
| ctrl+y         | copy selected command to clipboard            |
| ctrl+f         | toggle fuzzy / fts search mode                |
| ctrl+a         | add screen                                    |
| ctrl+e         | edit selected pattern                         |
| ctrl+x         | delete selected (asks y/n)                    |
| esc            | clear query, or quit if empty                 |
| ctrl+c         | quit                                          |

In the add/edit form: `tab`/`shift+tab` move between fields, `enter`
advances (saves on the last field), `ctrl+s` saves from anywhere, `esc`
cancels.

### Shell integration

The TUI renders on stderr, so stdout carries only the selected command:

```sh
htf | pbcopy          # copy selection to clipboard
eval "$(htf)"         # run selection immediately (live dangerously)
```

Nicer: a zle widget that drops the selection into your prompt to edit
before running (add to `.zshrc`):

```zsh
htf-insert() {
  local out
  out="$(htf)"
  if [[ -n $out ]]; then
    LBUFFER+="$out"
  fi
  zle reset-prompt
}
zle -N htf-insert
bindkey '^[h' htf-insert   # alt+h
```

## Storage

SQLite at `$XDG_CONFIG_HOME/htf/htf.db` (`~/Library/Application Support/htf/htf.db`
on macOS). Override with `$HTF_DB`.

## Architecture

```
main.go              urfave/cli v3 entrypoint: `add` subcommand + default TUI action
internal/pattern/    Pattern domain type, tag parsing, search-text assembly
internal/store/      Store interface + SQLite implementation
internal/tui/        Bubble Tea app
  tui.go             root model: screen routing, store side-effects, help bar
  view.go            search/browse screen (fuzzy + FTS5 modes)
  form.go            shared add/edit form
  fill.go            placeholder fill screen with live preview
  keys.go            per-screen keymaps (drives context-aware help)
  styles.go          lipgloss styles
```

Extension points, deliberately:

- **Backends** — everything depends on `store.Store`. A Turso/libsql
  backend is one new file implementing six methods plus a switch in
  `openStore()`.
- **Screens** — sub-models never touch the store; they emit typed intent
  messages (`saveRequestMsg`, `deleteRequestMsg`, …) that the root
  handles. A new screen is a sub-model + keymap + a `Screen` constant +
  a routing case, and the help bar picks it up automatically.
- **Search** — `refilter()` in view.go is the single place ranking
  happens; both modes feed the same result/highlight shape, so adding a
  third mode (embeddings, say) doesn't touch rendering. The view screen
  holds a read-only `store.Searcher`; mutations still flow through
  root-handled intent messages.
- **Schema** — migrations are an append-only slice tracked by
  `PRAGMA user_version`; FTS objects are managed separately so builds
  with and without the tag coexist against the same database.

## Tests

```sh
make test    # go test -tags sqlite_fts5 ./...
```

Covers store CRUD, FTS search/trigger sync, v1→v2 schema migration,
placeholder parsing/filling, and the full TUI flows (both search modes,
add, edit, fill, delete-with-confirm, usage-ordering, esc semantics,
context help) by driving the Bubble Tea models with synthetic key
events. Without the build tag, FTS tests skip and the fallback paths
are exercised instead.
