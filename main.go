// htf — "how the f*ck do i…" — a personal CLI pattern toolkit.
//
//	htf add "tar -xzvf file.tar.gz" -d "extract gzipped tarball" -t tar,files
//	htf   # opens the TUI (search / view / add / edit / delete)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/urfave/cli/v3"

	"htf/internal/pattern"
	patternsearch "htf/internal/search"
	"htf/internal/store"
	"htf/internal/tui"
	"htf/pkg/xdgbd"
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
				Name:      "search",
				Usage:     "non-interactive search; prints matching commands to stdout",
				ArgsUsage: "<query>",
				Description: "Ranks exact words and phrases before fuzzy abbreviations.\n" +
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
				Action:    a.runImport,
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

	selected, err := tui.Run(s)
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
// Swapping in another backend (e.g. Turso/libsql) only requires
// returning a different store.Store implementation here.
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
		if err := store.PrepareSQLite(p); err != nil {
			return "", err
		}
		return p, nil
	}
	dirs, err := xdgbd.New("htf")
	if err != nil {
		return "", err
	}
	stateDir, err := dirs.State.Path()
	if err != nil {
		return "", fmt.Errorf("resolve state directory: %w", err)
	}
	configDir, err := dirs.Config.Path()
	if err != nil {
		return "", fmt.Errorf("resolve legacy config directory: %w", err)
	}
	statePath := filepath.Join(stateDir, "htf.db")
	legacyPath := filepath.Join(configDir, "htf.db")
	if err := store.RelocateSQLite(legacyPath, statePath); err != nil {
		return "", err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", fmt.Errorf("create state directory: %w", err)
	}
	return statePath, nil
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
		fmt.Fprintf(a.stdout, "%d\t%s\t%s\t%s\n", p.ID, p.Command, p.TagString(), p.Description)
	}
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

	var r io.Reader = a.stdin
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
	result, err := s.Merge(patterns)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "imported %d pattern(s), skipped %d duplicate/empty\n", result.Added, result.Skipped)
	return nil
}
