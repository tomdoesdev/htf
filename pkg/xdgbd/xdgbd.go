// Package xdgbd reads and writes application files in each platform's
// standard locations: the XDG Base Directory specification on Linux/BSD,
// Apple conventions (~/Library) on macOS, and Known Folders on Windows.
//
// An [App] is a set of five directories, one per kind of file the spec
// defines. Each is a [Dir] with the same small API:
//
//	app, err := xdgbd.New("loom")
//	cfg, err := app.Config.ReadFile("loom.toml")
//	err = app.State.WriteFile("last-run.json", data)         // atomic
//	f, err := app.Cache.Create("index.db")                   // buffered, atomic on Close
//	tmpl, err := template.ParseFS(app.Data.FS(), "tmpl/*")   // any Dir is an fs.FS
//
// XDG environment variables (XDG_CONFIG_HOME etc.) are honored on every
// platform when set to an absolute path, so power users and tests can
// redirect everything. Otherwise, per-platform defaults apply:
//
//	          Linux/BSD          macOS                             Windows
//	Config    ~/.config          ~/Library/Application Support     %APPDATA%
//	Data      ~/.local/share     ~/Library/Application Support     %APPDATA%
//	State     ~/.local/state     ~/Library/Application Support     %LOCALAPPDATA%
//	Cache     ~/.cache           ~/Library/Caches                  %LOCALAPPDATA%\<app>\cache
//	Runtime   $XDG_RUNTIME_DIR on all platforms; no fallback exists, so
//	          Runtime methods return an error when it is unset.
//
// The app name is appended to every base directory. Reads search the user
// directory first, then system directories (XDG_CONFIG_DIRS / XDG_DATA_DIRS,
// /Library/Application Support, %PROGRAMDATA%), so user files shadow
// system-wide defaults. Writes always go to the user directory, creating it
// with mode 0700 as the spec requires, and are atomic: content lands in a
// temp file that is fsynced and renamed into place, so readers never observe
// a partial file. Written files have mode 0600, since config and state
// routinely contain secrets; loosen it yourself if you must.
//
// Note that on macOS and Windows the platform provides fewer distinct
// locations than the spec defines, so some kinds share a directory (see the
// table). File names distinguish them; avoid reusing a name across kinds.
package xdgbd

import (
	"fmt"
	"path/filepath"
	"strings"
)

// App resolves standard file locations for a named application.
type App struct {
	Config  Dir
	Data    Dir
	State   Dir
	Cache   Dir
	Runtime Dir
}

// New returns an App whose files live under an app-named subfolder of each
// platform base directory, e.g. ~/.config/<name> on Linux. Names are one local
// path component so no Dir can escape its platform base directory.
func New(name string) (App, error) {
	if err := validateAppName(name); err != nil {
		return App{}, err
	}
	return App{
		Config:  Dir{app: name, kind: kindConfig},
		Data:    Dir{app: name, kind: kindData},
		State:   Dir{app: name, kind: kindState},
		Cache:   Dir{app: name, kind: kindCache},
		Runtime: Dir{app: name, kind: kindRuntime},
	}, nil
}

func validateAppName(name string) error {
	if name == "" || name == "." || strings.ContainsAny(name, `/\\`) || !filepath.IsLocal(name) {
		return fmt.Errorf("xdgbd: invalid application name %q", name)
	}
	return nil
}
