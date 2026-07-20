# htf — how the f\*ck do i…

A personal CLI pattern toolkit. Save commands you never remember, tag and
describe them, then complete them in a TUI when you inevitably forget.

## Install

```sh
go install github.com/tomdoesdev/htf@latest
```

Or build the current checkout:

```sh
make build        # go build -o ./bin/htf .
mv ./bin/htf ~/bin/     # or wherever
```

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
htf search "extract tarball" -n 1    # command-aware fuzzy and metadata search
htf list                             # TSV dump: id, command, tags, description
htf show 12                          # print one pattern by ID
htf edit 12 -d "updated description" # change only the supplied fields
htf delete 12                        # delete immediately by ID
htf export > patterns.json           # backup / sync
htf import patterns.json             # merge (skips exact duplicates)
htf import --replace patterns.json   # also refresh matching descriptions and tags
```

### TUI

```sh
htf
```

Opens with an editable command bar. Type a command directly, or describe what
you need and use `tab`/`shift+tab` to cycle saved patterns. Press `enter` to add
the highlighted pattern to the editable command buffer. Exact commands,
terms rank by coverage, then by command-aware fuzzy quality, with useful
abbreviations such as `gitlog`. Command text is preferred over tags and
descriptions, while partial metadata matches remain available. The CLI and TUI
use the same ranker.

Completions appear after you start typing in a command segment. The list uses
the full terminal width and all remaining terminal height. Matches scoring 100
or higher are shown by default. If none reach 100, the best matches within 10
points of the highest score are shown. Press `ctrl+g` to toggle everything else.

Type `|` in the command buffer to start another pipeline stage. Suggestions
reset and filter only against the text after the latest delimiter; `enter` adds
the highlighted pattern to that stage.

| Key            | Action                                        |
| -------------- | --------------------------------------------- |
| type           | enter a command or filter saved completions    |
| ↑/↓, ctrl+p/n  | choose a completion                            |
| tab/shift+tab  | cycle completions forward/backward              |
| enter          | add the highlighted pattern to the command buffer |
| ctrl+s         | print the command buffer to stdout and exit     |
| ctrl+y         | copy the command to clipboard and exit         |
| ctrl+h         | open command history                           |
| ctrl+g         | toggle less relevant suggestions               |
| ctrl+a         | add screen                                    |
| ctrl+e         | edit selected pattern                         |
| ctrl+x         | delete selected (asks y/n)                    |
| esc            | undo completion, clear input, or quit          |
| ctrl+c         | quit                                          |

In the add/edit form: `tab`/`shift+tab` move between fields, `enter`
advances (saves on the last field), `ctrl+s` saves from anywhere, `esc`
cancels.

When filling a command template, `ctrl+s` adds the rendered command to the
command buffer for review. `ctrl+y` copies the rendered command and exits directly.

### Command history

Press `ctrl+h` from the main screen to browse the latest 1,000 commands sent
to stdout or successfully copied through htf. History is newest-first and
searches the rendered command together with its source templates,
descriptions, tags, and filled values. Existing aggregate usage counts cannot
reconstruct old commands, so history starts empty when upgrading.

Press `enter` to load an entry's exact recorded command into the editable
command bar. `esc` returns to the history list without losing the command that
was already being built. `ctrl+y` copies an entry exactly and records the copy
as a new event; `ctrl+x` removes an entry after confirmation. Historical
pipelines remain reusable as exact commands.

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

## Tests

```sh
make check   # format check, vet, tests, and build
make race    # race-enabled tests
```
