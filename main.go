package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/tomdoesdev/htf/internal/pattern"
	patternsearch "github.com/tomdoesdev/htf/internal/search"
	"github.com/tomdoesdev/htf/internal/store"
	"github.com/tomdoesdev/htf/internal/tui"
)

func main() {
	app := newApplication(os.Stdin, os.Stdout, os.Stderr, openStore)
	if err := app.command().Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(app.stderr, "htf:", err)
		os.Exit(1)
	}
}

// application owns process I/O and persistence construction so command
// behavior can be tested without replacing global descriptors.
type application struct {
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer
	openStore func() (store.Store, error)
}

func newApplication(stdin io.Reader, stdout, stderr io.Writer, opener func() (store.Store, error)) application {
	return application{stdin: stdin, stdout: stdout, stderr: stderr, openStore: opener}
}

func (a application) command() *cli.Command {
	return &cli.Command{
		Name:  "htf",
		Usage: "save, tag, and search your CLI pattern toolkit",
		Description: "Run with no arguments to open the TUI.\n" +
			"The database lives in the platform state directory (override with $HTF_DB).",
		// No subcommand → open the TUI.
		Action: a.runTUI,
		Commands: []*cli.Command{
			{
				Name:      "add",
				Usage:     "add a pattern to the library",
				ArgsUsage: `"<command>"`,
				Description: "Quote the command so its own flags aren't parsed by htf:\n" +
					`   htf add "rsync -avz --delete src/ host:dst/" -d "mirror dir" -t rsync,sync`,
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:    "description",
						Aliases: []string{"d"},
						Usage:   "what the command does / when to use it",
					},
					&cli.StringFlag{
						Name:    "tags",
						Aliases: []string{"t"},
						Usage:   "comma-separated tags",
					},
				},
				Action: a.runAdd,
			},
			{
				Name:   "list",
				Usage:  "print all patterns (tab-separated: id, command, tags, description)",
				Action: a.runList,
			},
			{
				Name:      "show",
				Usage:     "print one pattern by ID",
				ArgsUsage: "<id>",
				Action:    a.runShow,
			},
			{
				Name:      "edit",
				Usage:     "update selected fields on a pattern",
				ArgsUsage: "<id>",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:    "command",
						Aliases: []string{"c"},
						Usage:   "replacement command",
					},
					&cli.StringFlag{
						Name:    "description",
						Aliases: []string{"d"},
						Usage:   "replacement description (empty clears it)",
					},
					&cli.StringFlag{
						Name:    "tags",
						Aliases: []string{"t"},
						Usage:   "replacement comma-separated tags (empty clears them)",
					},
				},
				Action: a.runEdit,
			},
			{
				Name:      "delete",
				Usage:     "delete a pattern by ID",
				ArgsUsage: "<id>",
				Action:    a.runDelete,
			},
			{
				Name:      "search",
				Usage:     "non-interactive search; prints matching commands to stdout",
				ArgsUsage: "<query>",
				Description: "Ranks command-aware fuzzy matches first, with partial metadata matching.\n" +
					`   Composable: htf search "extract tarball" -n 1`,
				Flags: []cli.Flag{
					&cli.IntFlag{
						Name:    "limit",
						Aliases: []string{"n"},
						Value:   10,
						Usage:   "maximum results to print",
					},
					&cli.BoolFlag{
						Name:    "long",
						Aliases: []string{"l"},
						Usage:   "include description and tags",
					},
				},
				Action: a.runSearch,
			},
			{
				Name:   "export",
				Usage:  "write the whole library as JSON to stdout",
				Action: a.runExport,
			},
			{
				Name:      "import",
				Usage:     "import patterns from a JSON file ('-' for stdin); skips exact duplicates",
				ArgsUsage: "<file|->",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name:  "replace",
						Usage: "replace descriptions and tags for exact command matches",
					},
				},
				Action: a.runImport,
			},
		},
	}
}

func (a application) runTUI(_ context.Context, _ *cli.Command) error {
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	selected, err := tui.Run(s, a.stderr)
	if err != nil {
		return err
	}
	if selected != "" {
		// stdout is kept clean by the TUI (it renders on stderr), so
		// the selection is pipeable: eval "$(htf)" / htf | pbcopy
		fmt.Fprintln(a.stdout, selected)
	}
	return nil
}

func (a application) runAdd(_ context.Context, c *cli.Command) error {
	command := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
	if command == "" {
		return fmt.Errorf(`nothing to add — usage: htf add "<command>" [-d desc] [-t tags]`)
	}

	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	id, err := s.Add(pattern.Pattern{
		Command:     command,
		Description: strings.TrimSpace(c.String("description")),
		Tags:        pattern.ParseTags(c.String("tags")),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "saved pattern #%d: %s\n", id, command)
	return nil
}

// openStore resolves the database path and opens the SQLite store.
func openStore() (store.Store, error) {
	path, err := dbPath()
	if err != nil {
		return nil, err
	}
	return store.OpenSQLite(path)
}

func dbPath() (string, error) {
	if p := os.Getenv("HTF_DB"); p != "" {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return "", fmt.Errorf("create database directory: %w", err)
		}
		return p, nil
	}
	stateDir, err := stateDirectory()
	if err != nil {
		return "", fmt.Errorf("resolve state directory: %w", err)
	}
	statePath := filepath.Join(stateDir, "htf.db")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", fmt.Errorf("create state directory: %w", err)
	}
	return statePath, nil
}

// stateDirectory resolves the one platform state location htf needs without
// carrying a general-purpose filesystem abstraction.
func stateDirectory() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "htf"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "htf"), nil
	}
	return filepath.Join(home, ".local", "state", "htf"), nil
}

func (a application) runList(_ context.Context, _ *cli.Command) error {
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	ps, err := s.List()
	if err != nil {
		return err
	}
	for _, p := range ps {
		writePattern(a.stdout, p)
	}
	return nil
}

// writePattern keeps list and show output identical for shell consumers.
func writePattern(w io.Writer, p pattern.Pattern) {
	fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", p.ID, p.Command, p.TagString(), p.Description)
}

// patternID validates the single positive ID accepted by management commands.
func patternID(c *cli.Command) (int64, error) {
	if c.Args().Len() != 1 {
		return 0, fmt.Errorf("expected exactly one pattern ID")
	}
	id, err := strconv.ParseInt(c.Args().First(), 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("invalid pattern ID %q", c.Args().First())
	}
	return id, nil
}

// runShow prints the same stable TSV row as list for one requested pattern.
func (a application) runShow(_ context.Context, c *cli.Command) error {
	id, err := patternID(c)
	if err != nil {
		return err
	}
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()
	p, err := s.Get(id)
	if err != nil {
		return err
	}
	writePattern(a.stdout, p)
	return nil
}

// runEdit changes only explicitly supplied flags so omitted metadata survives.
func (a application) runEdit(_ context.Context, c *cli.Command) error {
	id, err := patternID(c)
	if err != nil {
		return err
	}
	if !c.IsSet("command") && !c.IsSet("description") && !c.IsSet("tags") {
		return fmt.Errorf("nothing to edit: set --command, --description, or --tags")
	}
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()
	p, err := s.Get(id)
	if err != nil {
		return err
	}
	if c.IsSet("command") {
		p.Command = c.String("command")
	}
	if c.IsSet("description") {
		p.Description = c.String("description")
	}
	if c.IsSet("tags") {
		p.Tags = pattern.ParseTags(c.String("tags"))
	}
	if err := s.Update(p); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "updated pattern #%d: %s\n", id, strings.TrimSpace(p.Command))
	return nil
}

// runDelete treats the dedicated command and positive ID as explicit consent.
func (a application) runDelete(_ context.Context, c *cli.Command) error {
	id, err := patternID(c)
	if err != nil {
		return err
	}
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Delete(id); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "deleted pattern #%d\n", id)
	return nil
}

func (a application) runSearch(_ context.Context, c *cli.Command) error {
	query := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
	if query == "" {
		return fmt.Errorf(`usage: htf search "<query>" [-n limit] [--long]`)
	}

	limit := int(c.Int("limit"))
	if limit < 0 {
		return fmt.Errorf("limit cannot be negative")
	}

	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	all, err := s.List()
	if err != nil {
		return err
	}
	found := make([]pattern.Pattern, 0, len(all))
	for _, match := range patternsearch.Rank(query, all) {
		found = append(found, match.Pattern)
	}

	if limit > 0 && len(found) > limit {
		found = found[:limit]
	}
	for _, p := range found {
		if c.Bool("long") {
			fmt.Fprintf(a.stdout, "%s\t%s\t%s\n", p.Command, p.TagString(), p.Description)
		} else {
			fmt.Fprintln(a.stdout, p.Command)
		}
	}
	return nil
}

// exportPattern is the stable JSON shape for backup/sync; IDs and usage
// stats are deliberately excluded so exports merge cleanly anywhere.
type exportPattern struct {
	Command     string   `json:"command"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

func (a application) runExport(_ context.Context, _ *cli.Command) error {
	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	ps, err := s.List()
	if err != nil {
		return err
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Command != ps[j].Command {
			return ps[i].Command < ps[j].Command
		}
		if ps[i].Description != ps[j].Description {
			return ps[i].Description < ps[j].Description
		}
		return ps[i].TagString() < ps[j].TagString()
	})
	out := make([]exportPattern, len(ps))
	for i, p := range ps {
		out[i] = exportPattern{Command: p.Command, Description: p.Description, Tags: p.Tags}
	}
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func (a application) runImport(_ context.Context, c *cli.Command) error {
	src := c.Args().First()
	if src == "" {
		return fmt.Errorf("usage: htf import <file|->")
	}

	r := a.stdin
	if src != "-" {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}

	var incoming []exportPattern
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&incoming); err != nil {
		return fmt.Errorf("parse import: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("parse import: trailing JSON value")
		}
		return fmt.Errorf("parse import: %w", err)
	}

	s, err := a.openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	patterns := make([]pattern.Pattern, 0, len(incoming))
	for _, in := range incoming {
		patterns = append(patterns, pattern.Pattern{
			Command:     in.Command,
			Description: in.Description,
			Tags:        in.Tags,
		})
	}
	replace := c.Bool("replace")
	result, err := s.Merge(patterns, replace)
	if err != nil {
		return err
	}
	if replace {
		fmt.Fprintf(a.stdout, "imported %d pattern(s), updated %d, skipped %d duplicate/empty\n", result.Added, result.Updated, result.Skipped)
		return nil
	}
	fmt.Fprintf(a.stdout, "imported %d pattern(s), skipped %d duplicate/empty\n", result.Added, result.Skipped)
	return nil
}
