package xdgbd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

type kind int

const (
	kindConfig kind = iota
	kindData
	kindState
	kindCache
	kindRuntime
)

var xdgHome = [...]string{
	kindConfig:  "XDG_CONFIG_HOME",
	kindData:    "XDG_DATA_HOME",
	kindState:   "XDG_STATE_HOME",
	kindCache:   "XDG_CACHE_HOME",
	kindRuntime: "XDG_RUNTIME_DIR",
}

// writeDir is the single user-owned directory for a kind: the XDG variable
// if set to an absolute path (the spec says to ignore relative ones),
// otherwise the platform default, with the app name appended.
func writeDir(app string, k kind) (string, error) {
	if v := os.Getenv(xdgHome[k]); filepath.IsAbs(v) {
		return filepath.Join(v, app), nil
	}
	if k == kindRuntime {
		// The spec deliberately defines no fallback. Callers pick their own
		// (State, os.TempDir) rather than us inventing a wrong one.
		return "", errors.New("xdgbd: XDG_RUNTIME_DIR is not set")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "windows":
		// Known Folders, as materialized by the shell into env vars:
		// APPDATA = FOLDERID_RoamingAppData, LOCALAPPDATA = FOLDERID_LocalAppData.
		roaming := envOr("APPDATA", filepath.Join(home, "AppData", "Roaming"))
		local := envOr("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
		switch k {
		case kindState:
			return filepath.Join(local, app), nil
		case kindCache:
			return filepath.Join(local, app, "cache"), nil
		default: // config, data roam with the user profile
			return filepath.Join(roaming, app), nil
		}
	case "darwin":
		if k == kindCache {
			return filepath.Join(home, "Library", "Caches", app), nil
		}
		return filepath.Join(home, "Library", "Application Support", app), nil
	default: // linux and the BSDs: the spec itself
		base := map[kind]string{
			kindConfig: filepath.Join(home, ".config"),
			kindData:   filepath.Join(home, ".local", "share"),
			kindState:  filepath.Join(home, ".local", "state"),
			kindCache:  filepath.Join(home, ".cache"),
		}[k]
		return filepath.Join(base, app), nil
	}
}

// searchDirs is the ordered read path: user dir first, then system dirs.
// Only config and data have system search paths; state, cache and runtime
// are user-local by definition.
func searchDirs(app string, k kind) ([]string, error) {
	w, err := writeDir(app, k)
	if err != nil {
		return nil, err
	}
	dirs := []string{w}
	if k != kindConfig && k != kindData {
		return dirs, nil
	}
	env := "XDG_CONFIG_DIRS"
	if k == kindData {
		env = "XDG_DATA_DIRS"
	}
	list := os.Getenv(env)
	if list == "" {
		list = systemDirs(k)
	}
	for _, d := range filepath.SplitList(list) {
		if filepath.IsAbs(d) { // spec: ignore relative entries
			dirs = append(dirs, filepath.Join(d, app))
		}
	}
	return dirs, nil
}

func systemDirs(k kind) string {
	switch runtime.GOOS {
	case "windows":
		return os.Getenv("ProgramData") // FOLDERID_ProgramData
	case "darwin":
		return "/Library/Application Support"
	default:
		if k == kindConfig {
			return "/etc/xdg"
		}
		return "/usr/local/share" + string(os.PathListSeparator) + "/usr/share"
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
