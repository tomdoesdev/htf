package xdgbd

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
)

// File is a pending write. Data goes through an internal buffer into a
// hidden temp file in the destination directory; Close flushes, fsyncs and
// renames it into place in one atomic step, so concurrent readers see
// either the old content or the new, never a torn file. Abort discards
// everything.
//
// File implements io.Writer, io.StringWriter, io.ReaderFrom and io.Closer.
type File struct {
	w    *bufio.Writer
	tmp  *os.File
	dest string
	done bool
}

func newFile(dest string) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".tmp-*")
	if err != nil {
		return nil, err
	}
	return &File{w: bufio.NewWriter(tmp), tmp: tmp, dest: dest}, nil
}

// Name returns the destination path the file will have after Close.
func (f *File) Name() string { return f.dest }

func (f *File) Write(p []byte) (int, error) {
	if f.done {
		return 0, os.ErrClosed
	}
	return f.w.Write(p)
}

func (f *File) WriteString(s string) (int, error) {
	if f.done {
		return 0, os.ErrClosed
	}
	return f.w.WriteString(s)
}

func (f *File) ReadFrom(r io.Reader) (int64, error) {
	if f.done {
		return 0, os.ErrClosed
	}
	return f.w.ReadFrom(r)
}

// Close commits: flush, fsync, rename into place. On any error the temp
// file is removed and the destination is untouched. Close after Close or
// Abort returns os.ErrClosed.
func (f *File) Close() error {
	if f.done {
		return os.ErrClosed
	}
	f.done = true
	err := f.w.Flush()
	if err == nil {
		err = f.tmp.Sync() // survive the power cut, skip the 3am page
	}
	if cerr := f.tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = replaceFile(f.tmp.Name(), f.dest)
	}
	if err != nil {
		os.Remove(f.tmp.Name())
		return err
	}
	syncParent(f.dest) // make the rename itself durable; best effort
	return nil
}

// Abort discards the pending write. It is a no-op after Close has
// succeeded, so it is safe to defer unconditionally.
func (f *File) Abort() error {
	if f.done {
		return nil
	}
	f.done = true
	f.tmp.Close()
	return os.Remove(f.tmp.Name())
}

// syncParent fsyncs the directory containing path so the rename is on
// disk. Not all platforms support fsync on directories (Windows doesn't);
// failure costs durability of the metadata, not correctness, so errors are
// ignored.
func syncParent(path string) {
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return
	}
	d.Sync()
	d.Close()
}
