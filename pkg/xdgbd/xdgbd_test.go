package xdgbd

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// point every XDG var at a temp tree so tests never touch the real home.
func testApp(t *testing.T) (App, string) {
	t.Helper()
	root := t.TempDir()
	sub := [...]string{"config", "data", "state", "cache", "run"}
	for k, env := range xdgHome {
		t.Setenv(env, filepath.Join(root, sub[k]))
	}
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(root, "etc-xdg"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(root, "usr-share"))
	app, err := New("myapp")
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	return app, root
}

func TestNewRejectsInvalidNames(t *testing.T) {
	for _, name := range []string{"", ".", "../escape", "nested/app", `nested\\app`} {
		if _, err := New(name); err == nil {
			t.Errorf("New(%q) succeeded", name)
		}
	}
	if _, err := (Dir{}).Path(); err == nil {
		t.Error("zero-value Dir unexpectedly resolved a base directory")
	}
}

func TestUnixDefaultsUseXDGLayout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses Known Folder defaults")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, env := range xdgHome {
		t.Setenv(env, "")
	}
	t.Setenv("XDG_CONFIG_DIRS", "")
	t.Setenv("XDG_DATA_DIRS", "")

	app, err := New("myapp")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		dir  Dir
		want string
	}{
		{"config", app.Config, filepath.Join(home, ".config", "myapp")},
		{"data", app.Data, filepath.Join(home, ".local", "share", "myapp")},
		{"state", app.State, filepath.Join(home, ".local", "state", "myapp")},
		{"cache", app.Cache, filepath.Join(home, ".cache", "myapp")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.dir.Path()
			if err != nil || got != tc.want {
				t.Fatalf("Path() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}

	configPaths, err := app.Config.SearchPaths()
	if err != nil || len(configPaths) < 2 || configPaths[1] != filepath.Join("/etc/xdg", "myapp") {
		t.Fatalf("config search paths = %v, %v", configPaths, err)
	}
	dataPaths, err := app.Data.SearchPaths()
	if err != nil || len(dataPaths) < 3 || dataPaths[1] != filepath.Join("/usr/local/share", "myapp") || dataPaths[2] != filepath.Join("/usr/share", "myapp") {
		t.Fatalf("data search paths = %v, %v", dataPaths, err)
	}
}

func TestRoundTrip(t *testing.T) {
	a, root := testApp(t)
	if err := a.Config.WriteFile("settings.toml", []byte("x = 1")); err != nil {
		t.Fatal(err)
	}
	got, err := a.Config.ReadFile("settings.toml")
	if err != nil || string(got) != "x = 1" {
		t.Fatalf("got %q, %v", got, err)
	}
	want := filepath.Join(root, "config", "myapp", "settings.toml")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("expected file at %s: %v", want, err)
	}
}

func TestNestedNameCreatesDirs(t *testing.T) {
	a, _ := testApp(t)
	if err := a.Data.WriteFile(filepath.Join("themes", "dark.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Data.ReadFile("themes/dark.json"); err != nil {
		t.Fatal(err)
	}
}

func TestSearchOrderUserShadowsSystem(t *testing.T) {
	a, root := testApp(t)
	sys := filepath.Join(root, "etc-xdg", "myapp")
	os.MkdirAll(sys, 0o755)
	os.WriteFile(filepath.Join(sys, "c.ini"), []byte("system"), 0o644)

	got, err := a.Config.ReadFile("c.ini")
	if err != nil || string(got) != "system" {
		t.Fatalf("got %q, %v", got, err)
	}
	a.Config.WriteFile("c.ini", []byte("user"))
	got, _ = a.Config.ReadFile("c.ini")
	if string(got) != "user" {
		t.Fatalf("user dir should shadow system dirs, got %q", got)
	}
}

func TestMissingIsErrNotExist(t *testing.T) {
	a, _ := testApp(t)
	if _, err := a.State.ReadFile("nope"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want fs.ErrNotExist, got %v", err)
	}
}

func TestRejectsEscapingNames(t *testing.T) {
	a, _ := testApp(t)
	for _, bad := range []string{"../evil", "/etc/passwd", "a/../../b"} {
		if err := a.Config.WriteFile(bad, nil); err == nil {
			t.Fatalf("write accepted %q", bad)
		}
		if _, err := a.Config.Open(bad); err == nil {
			t.Fatalf("open accepted %q", bad)
		}
		if err := a.Config.Remove(bad); err == nil {
			t.Fatalf("remove accepted %q", bad)
		}
	}
}

func TestDirPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose POSIX directory permissions")
	}
	a, _ := testApp(t)
	a.State.WriteFile("s", nil)
	dir, _ := a.State.Path()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("spec requires 0700 dirs, got %o", perm)
	}
}

func TestRemove(t *testing.T) {
	a, _ := testApp(t)
	a.Cache.WriteFile("blob", []byte("x"))
	if err := a.Cache.Remove("blob"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Cache.ReadFile("blob"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want gone, got %v", err)
	}
}

func TestRuntimeErrorsWhenUnset(t *testing.T) {
	a, _ := testApp(t)
	if err := a.Runtime.WriteFile("sock", nil); err != nil {
		t.Fatal(err) // set in testApp -> works
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := a.Runtime.Path(); err == nil {
		t.Fatal("expected error when XDG_RUNTIME_DIR unset")
	}
	if _, err := a.Runtime.ReadFile("sock"); err == nil {
		t.Fatal("reads should surface the same error")
	}
}

// ---- atomic writer ----------------------------------------------------

func TestCreateCommitOnClose(t *testing.T) {
	a, _ := testApp(t)
	f, err := a.State.Create("journal")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Abort()
	io.WriteString(f, "hello ")
	if _, err := io.Copy(f, strings.NewReader("world")); err != nil { // exercises ReadFrom
		t.Fatal(err)
	}
	// invisible until Close
	if _, err := a.State.ReadFile("journal"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("file visible before Close: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got, _ := a.State.ReadFile("journal")
	if string(got) != "hello world" {
		t.Fatalf("got %q", got)
	}
	if err := f.Abort(); err != nil { // deferred Abort after Close must be a no-op
		t.Fatalf("Abort after Close: %v", err)
	}
	if _, err := f.Write(nil); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("write after Close: %v", err)
	}
	if err := f.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("double Close: %v", err)
	}
}

func TestAbortLeavesNothing(t *testing.T) {
	a, _ := testApp(t)
	f, _ := a.Cache.Create("big")
	io.WriteString(f, "partial")
	if err := f.Abort(); err != nil {
		t.Fatal(err)
	}
	dir, _ := a.Cache.Path()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected empty dir, got %v", entries)
	}
}

func TestNoTempLitterAfterClose(t *testing.T) {
	a, _ := testApp(t)
	a.Cache.WriteFile("blob", []byte("data"))
	dir, _ := a.Cache.Path()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "blob" {
		t.Fatalf("expected exactly blob, got %v", entries)
	}
}

func TestWriteFileAtomicallyOverwrites(t *testing.T) {
	a, _ := testApp(t)
	if err := a.State.WriteFile("value", []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := a.State.WriteFile("value", []byte("new")); err != nil {
		t.Fatal(err)
	}
	got, err := a.State.ReadFile("value")
	if err != nil || string(got) != "new" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// ---- fs.FS ------------------------------------------------------------

func TestFSUnionAndShadowing(t *testing.T) {
	a, root := testApp(t)
	sys := filepath.Join(root, "usr-share", "myapp", "tmpl")
	os.MkdirAll(sys, 0o755)
	os.WriteFile(filepath.Join(sys, "base.tmpl"), []byte("system-base"), 0o644)
	os.WriteFile(filepath.Join(sys, "footer.tmpl"), []byte("system-footer"), 0o644)
	a.Data.WriteFile("tmpl/base.tmpl", []byte("user-base"))

	fsys := a.Data.FS()

	// shadowing: user copy wins
	got, err := fs.ReadFile(fsys, "tmpl/base.tmpl")
	if err != nil || string(got) != "user-base" {
		t.Fatalf("got %q, %v", got, err)
	}
	// union listing: both dirs contribute, sorted, no dupes
	entries, err := fs.ReadDir(fsys, "tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "base.tmpl,footer.tmpl" {
		t.Fatalf("got %v", names)
	}
	// walkable from the root
	var walked []string
	fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			walked = append(walked, p)
		}
		return nil
	})
	if len(walked) != 2 {
		t.Fatalf("walk found %v", walked)
	}
	// standard invalid-path semantics
	if _, err := fsys.Open("../escape"); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	if _, err := fs.Stat(fsys, "tmpl/base.tmpl"); err != nil {
		t.Fatal(err)
	}
}

func TestFSTestFS(t *testing.T) {
	// fstest.TestFS is the compliance suite for fs.FS implementations.
	a, _ := testApp(t)
	a.Config.WriteFile("a.conf", []byte("a"))
	a.Config.WriteFile("sub/b.conf", []byte("b"))
	if err := fstest.TestFS(a.Config.FS(), "a.conf", "sub/b.conf"); err != nil {
		t.Fatal(err)
	}
}
