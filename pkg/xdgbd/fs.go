package xdgbd

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// dirFS presents a Dir's search path as one read-only filesystem. Lookups
// return the first match (user shadows system); directory listings are the
// union of every search directory. Paths are resolved per call, so env var
// changes (tests, mainly) are picked up.
type dirFS struct {
	d Dir
}

var _ interface {
	fs.FS
	fs.ReadFileFS
	fs.ReadDirFS
	fs.StatFS
} = dirFS{}

func (fsys dirFS) Open(name string) (fs.File, error) {
	var f fs.File
	err := fsys.first(name, "open", func(path string) (err error) {
		f, err = os.Open(path)
		return err
	})
	return f, err
}

func (fsys dirFS) Stat(name string) (fs.FileInfo, error) {
	var info fs.FileInfo
	err := fsys.first(name, "stat", func(path string) (err error) {
		info, err = os.Stat(path)
		return err
	})
	return info, err
}

func (fsys dirFS) ReadFile(name string) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// ReadDir merges entries from every search directory. On a name collision
// the earlier (more specific) directory wins, matching Open.
func (fsys dirFS) ReadDir(name string) ([]fs.DirEntry, error) {
	dirs, err := fsys.dirs(name, "readdir")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []fs.DirEntry
	found := false
	for _, dir := range dirs {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		found = true
		for _, e := range entries {
			if !seen[e.Name()] {
				seen[e.Name()] = true
				out = append(out, e)
			}
		}
	}
	if !found {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

// first runs op against each search directory until one succeeds, mapping
// the not-found case to a proper fs.PathError.
func (fsys dirFS) first(name, op string, try func(path string) error) error {
	dirs, err := fsys.dirs(name, op)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		err := try(filepath.Join(dir, filepath.FromSlash(name)))
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

func (fsys dirFS) dirs(name, op string) ([]string, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	dirs, err := fsys.d.SearchPaths()
	if err != nil {
		return nil, &fs.PathError{Op: op, Path: name, Err: err}
	}
	return dirs, nil
}
