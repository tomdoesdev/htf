# htf — how the f\*ck do i…

A personal CLI pattern toolkit. Save commands you never remember, tag and
describe them, then search them in a TUI when you inevitably forget.

## Install

```sh
make build        # go build -o ./bin/htf .
mv ./bin/htf ~/bin/     # or wherever
```

Requires cgo for `mattn/go-sqlite3` (works out of the box on macOS).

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

Use `.env("NAME")` to read an environment variable when the command is
selected or copied. It can be a standalone expression or provide all or part
of a field's default:

```sh
htf add 'ssh {{username:.env("USER")}}@{{server:localhost}}'
htf add 'cd {{project:/Users/.env("USER")/src}}'
```

The first command still shows editable `username` and `server` fields, with
their defaults resolved to the current environment value and `localhost`.
Use `{{.env("NAME")}}` when no editable field is needed. Undefined environment
variables expand to an empty string.

### Other subcommands

```sh
htf search "extract tarball" -n 1    # exact words first, fuzzy abbreviations too
htf list                             # TSV dump: id, command, tags, description
htf export > patterns.json           # backup / sync
htf import patterns.json             # merge (skips exact duplicates)
```

### TUI

```sh
htf
```

Opens in **view** mode: type to search across command, description, and
tags; matched characters in the command are highlighted. Exact commands,
phrases, and word-prefix matches rank first, with fuzzy matching for useful
abbreviations such as `gitlog`. The CLI and TUI use the same ranker.

Ordering when the query is empty is recency-of-use: patterns you select
bubble to the top, shell-history style.

| Key            | Action                                        |
| -------------- | --------------------------------------------- |
| type           | search                                        |
| ↑/↓, ctrl+p/n  | move cursor                                   |
| enter          | select — prints the command to stdout on exit; opens the fill screen for templates |
| ctrl+y         | copy selected command to clipboard            |
| ctrl+b         | open the pipeline builder                      |
| ctrl+h         | open command history                           |
| ctrl+a         | add screen                                    |
| ctrl+e         | edit selected pattern                         |
| ctrl+x         | delete selected (asks y/n)                    |
| esc            | clear query, or quit if empty                 |
| ctrl+c         | quit                                          |

In the add/edit form: `tab`/`shift+tab` move between fields, `enter`
advances (saves on the last field), `ctrl+s` saves from anywhere, `esc`
cancels.

When filling a command template, `ctrl+s` uses the rendered command and
prints it to stdout on exit. `ctrl+y` copies the rendered command to the
clipboard and exits without printing it.

### Pipeline builder

Press `ctrl+b` from the main screen to build an ordered command pipeline from
saved patterns. The upper pane shows the stages and combined command while the
lower pane remains a searchable pattern library. Pipelines live only for the
current TUI session.

In the library pane, search normally and press `enter` to add the selected
pattern. Templates open the familiar fill screen before being appended; the
same pattern can be added multiple times with independent values. Press `tab`
to focus the pipeline pane, then use `up`/`down` to select a stage, `enter` to
edit its fields, `left`/`right` to reorder it, or `ctrl+x` to remove it.

From either pane, `ctrl+s` prints the combined pipeline to stdout and exits,
while `ctrl+y` copies it and exits without printing. `esc` clears a builder
search first, then returns to the main screen without discarding the in-progress
pipeline.

### Command history

Press `ctrl+h` from the main screen to browse the latest 1,000 commands sent
to stdout or successfully copied through htf. History is newest-first and
searches the rendered command together with its source templates,
descriptions, tags, and filled values. Existing aggregate usage counts cannot
reconstruct old commands, so history starts empty when upgrading.

Press `enter` to reuse an entry. A templated pattern opens the fill screen with
its historical values as defaults, while a pipeline opens a temporary builder
containing its historical stages. Leaving that temporary builder restores any
pipeline draft that was already in progress. Plain patterns without editable
fields are emitted exactly as recorded. `ctrl+y` copies an entry exactly and
records the copy as a new event; `ctrl+x` removes an entry after confirmation.

History snapshots remain usable after source patterns are edited or deleted.
Because filled commands and values can contain sensitive text, remove an entry
with `ctrl+x` when it should not remain in local history. Older entries are
pruned automatically beyond the 1,000-entry limit. History is intentionally
excluded from pattern import and export.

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

SQLite lives in the platform state directory:

- Linux/BSD: `$XDG_STATE_HOME/htf/htf.db` or `~/.local/state/htf/htf.db`
- macOS: `$XDG_STATE_HOME/htf/htf.db` or `~/.local/state/htf/htf.db`
- Windows: `%LOCALAPPDATA%\htf\htf.db`

Override the location with `$HTF_DB`. This storage layout is intentionally a
breaking change: databases from earlier releases are not migrated. Export with
the old binary and import into this release when preserving an old library.

## Architecture

```
main.go              urfave/cli v3 entrypoint: `add` subcommand + default TUI action
internal/pattern/    Pattern domain type, tag parsing, search-text assembly
internal/pipeline/   Session-only ordered pipeline and filled-stage snapshots
internal/history/    Persistent rendered-command and source-stage snapshots
internal/search/     shared exact/word-prefix/fuzzy ranking
internal/store/      Store interface + SQLite implementation
internal/tui/        Bubble Tea app
  tui.go             root model: screen routing, store side-effects, help bar
  browser.go         reusable ranked pattern browser
  view.go            main library actions and rendering helpers
  builder.go         two-pane pipeline assembly screen
  history.go         searchable command history and reuse intents
  form.go            shared add/edit form
  fill.go            placeholder fill screen with live preview
  keys.go            per-screen keymaps (drives context-aware help)
  styles.go          lipgloss styles
pkg/xdgbd/           cross-platform config/state/cache path resolution
```

Extension points, deliberately:

- **Backends** — everything depends on `store.Store`. A Turso/libsql
  backend is one implementation plus a switch in `openStore()`.
- **Screens** — sub-models never touch the store; they emit typed intent
  messages (`saveRequestMsg`, `deleteRequestMsg`, …) that the root
  handles. A new screen is a sub-model + keymap + a `Screen` constant +
  a routing case, and the help bar picks it up automatically.
- **Search** — `internal/search` owns ranking and highlight offsets for both
  CLI and TUI callers. Persistence remains unaware of search behavior.
- **Schema** — migrations are an append-only slice tracked by
  `PRAGMA user_version` and serialized across concurrently starting processes.

## Tests

```sh
make check   # format check, vet, tests, and build
make race    # race-enabled tests
```

Covers store CRUD and concurrent initialization, schema migration and history
retention, hybrid search ranking, CLI import/export/search, placeholder
parsing/filling, `xdgbd`, and full TUI flows by driving Bubble Tea models with
synthetic key events.
