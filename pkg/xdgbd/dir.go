package xdgbd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Dir is one kind of application directory (config, data, state, cache or
// runtime). Reads consult the full platform search path, most specific
// first; writes go to the user-owned directory only. Obtain Dirs from
// [New]; the zero value is not useful.
//
// name arguments are slash- or OS-separated relative paths and may nest
// ("themes/dark.toml"); absolute paths and paths escaping the directory
// are rejected.
type Dir struct {
	app  string
	kind kind
}

// Path returns the user-owned directory files are written to. It does not
// create it; Create and WriteFile do that on demand.
func (d Dir) Path() (string, error) {
	if err := validateAppName(d.app); err != nil {
		return "", err
	}
	return writeDir(d.app, d.kind)
}

// SearchPaths returns the ordered list of directories reads consult:
// Path first, then any system directories. Useful for --help output and
// debugging "where is my config coming from".
func (d Dir) SearchPaths() ([]string, error) {
	if err := validateAppName(d.app); err != nil {
		return nil, err
	}
	return searchDirs(d.app, d.kind)
}

// Open opens the named file for reading, searching the platform paths and
// returning the first match. The caller owns the returned file; wrap it in
// a bufio.Reader for many small reads.
func (d Dir) Open(name string) (*os.File, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	dirs, err := d.SearchPaths()
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		f, err := os.Open(filepath.Join(dir, name))
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("xdgbd: %s not found in %v: %w", name, dirs, fs.ErrNotExist)
}

// ReadFile reads the named file from the search path.
func (d Dir) ReadFile(name string) ([]byte, error) {
	f, err := d.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// Create begins an atomic, buffered write of the named file in the user
// directory, creating parent directories (mode 0700) as needed. Nothing is
// visible at the destination until Close succeeds. Recommended shape:
//
//	f, err := app.State.Create("journal.db")
//	if err != nil { return err }
//	defer f.Abort() // no-op once Close has succeeded
//	if _, err := io.Copy(f, src); err != nil { return err }
//	return f.Close()
func (d Dir) Create(name string) (*File, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	dir, err := d.Path()
	if err != nil {
		return nil, err
	}
	return newFile(filepath.Join(dir, name))
}

// WriteFile atomically writes data to the named file in the user directory.
func (d Dir) WriteFile(name string, data []byte) error {
	f, err := d.Create(name)
	if err != nil {
		return err
	}
	defer f.Abort()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Close()
}

// Remove deletes the named file from the user directory. Files in system
// directories are never touched.
func (d Dir) Remove(name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	dir, err := d.Path()
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, name))
}

// FS returns a read-only [fs.FS] over the search path, with user files
// shadowing system files of the same name. It satisfies fs.ReadFileFS,
// fs.ReadDirFS and fs.StatFS, so it composes with fs.WalkDir, fs.Glob,
// template.ParseFS and friends. Directory listings are the union of all
// search directories. Use Dir methods, not the FS, for writing.
func (d Dir) FS() fs.FS { return dirFS{d} }

func checkName(name string) error {
	if !filepath.IsLocal(name) {
		return fmt.Errorf("xdgbd: invalid file name %q", name)
	}
	return nil
}
