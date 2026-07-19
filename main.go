// htf — "how the f*ck do i…" — a personal CLI pattern toolkit.
//
//	htf add "tar -xzvf file.tar.gz" -d "extract gzipped tarball" -t tar,files
//	htf   # opens the TUI (search / view / add / edit / delete)
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sahilm/fuzzy"
	"github.com/urfave/cli/v3"

	"htf/internal/pattern"
	"htf/internal/store"
	"htf/internal/tui"
)

func main() {
	cmd := &cli.Command{
		Name:  "htf",
		Usage: "save, tag, and fuzzy-search your CLI pattern toolkit",
		Description: "Run with no arguments to open the TUI.\n" +
			"The database lives at $XDG_CONFIG_HOME/htf/htf.db (override with $HTF_DB).",
		// No subcommand → open the TUI.
		Action: runTUI,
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
				Action: runAdd,
			},
			{
				Name:   "list",
				Usage:  "print all patterns (tab-separated: id, command, tags, description)",
				Action: runList,
			},
			{
				Name:      "search",
				Usage:     "non-interactive search; prints matching commands to stdout",
				ArgsUsage: "<query>",
				Description: "Uses FTS5 when available, falling back to fuzzy matching.\n" +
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
				Action: runSearch,
			},
			{
				Name:   "export",
				Usage:  "write the whole library as JSON to stdout",
				Action: runExport,
			},
			{
				Name:      "import",
				Usage:     "import patterns from a JSON file ('-' for stdin); skips exact duplicates",
				ArgsUsage: "<file|->",
				Action:    runImport,
			},
		},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "htf:", err)
		os.Exit(1)
	}
}

func runTUI(_ context.Context, _ *cli.Command) error {
	s, err := openStore()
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
		fmt.Println(selected)
	}
	return nil
}

func runAdd(_ context.Context, c *cli.Command) error {
	command := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
	if command == "" {
		return fmt.Errorf(`nothing to add — usage: htf add "<command>" [-d desc] [-t tags]`)
	}

	s, err := openStore()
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
	fmt.Printf("saved pattern #%d: %s\n", id, command)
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
		return p, nil
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	dir := filepath.Join(cfg, "htf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}
	return filepath.Join(dir, "htf.db"), nil
}

func runList(_ context.Context, _ *cli.Command) error {
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	ps, err := s.List()
	if err != nil {
		return err
	}
	for _, p := range ps {
		fmt.Printf("%d\t%s\t%s\t%s\n", p.ID, p.Command, p.TagString(), p.Description)
	}
	return nil
}

func runSearch(_ context.Context, c *cli.Command) error {
	query := strings.TrimSpace(strings.Join(c.Args().Slice(), " "))
	if query == "" {
		return fmt.Errorf(`usage: htf search "<query>" [-n limit] [--long]`)
	}

	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	var found []pattern.Pattern
	if s.SupportsFTS() {
		matches, err := s.SearchFTS(query)
		if err != nil {
			return err
		}
		for _, m := range matches {
			found = append(found, m.Pattern)
		}
	} else {
		all, err := s.List()
		if err != nil {
			return err
		}
		found = fuzzySearch(query, all)
	}

	limit := int(c.Int("limit"))
	if limit > 0 && len(found) > limit {
		found = found[:limit]
	}
	for _, p := range found {
		if c.Bool("long") {
			fmt.Printf("%s\t%s\t%s\n", p.Command, p.TagString(), p.Description)
		} else {
			fmt.Println(p.Command)
		}
	}
	return nil
}

// fuzzySearch is the CLI fallback ranking when FTS5 isn't compiled in.
func fuzzySearch(query string, ps []pattern.Pattern) []pattern.Pattern {
	haystack := make([]string, len(ps))
	for i, p := range ps {
		haystack[i] = p.SearchText()
	}
	var out []pattern.Pattern
	for _, m := range fuzzy.Find(query, haystack) {
		out = append(out, ps[m.Index])
	}
	return out
}

// exportPattern is the stable JSON shape for backup/sync; IDs and usage
// stats are deliberately excluded so exports merge cleanly anywhere.
type exportPattern struct {
	Command     string   `json:"command"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

func runExport(_ context.Context, _ *cli.Command) error {
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	ps, err := s.List()
	if err != nil {
		return err
	}
	out := make([]exportPattern, len(ps))
	for i, p := range ps {
		out[i] = exportPattern{Command: p.Command, Description: p.Description, Tags: p.Tags}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func runImport(_ context.Context, c *cli.Command) error {
	src := c.Args().First()
	if src == "" {
		return fmt.Errorf("usage: htf import <file|->")
	}

	var r io.Reader = os.Stdin
	if src != "-" {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}

	var incoming []exportPattern
	if err := json.NewDecoder(r).Decode(&incoming); err != nil {
		return fmt.Errorf("parse import: %w", err)
	}

	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Close()

	existing, err := s.List()
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	for _, p := range existing {
		seen[p.Command] = true
	}

	added, skipped := 0, 0
	for _, in := range incoming {
		cmd := strings.TrimSpace(in.Command)
		if cmd == "" || seen[cmd] {
			skipped++
			continue
		}
		if _, err := s.Add(pattern.Pattern{
			Command:     cmd,
			Description: strings.TrimSpace(in.Description),
			Tags:        in.Tags,
		}); err != nil {
			return err
		}
		seen[cmd] = true
		added++
	}
	fmt.Printf("imported %d pattern(s), skipped %d duplicate/empty\n", added, skipped)
	return nil
}
