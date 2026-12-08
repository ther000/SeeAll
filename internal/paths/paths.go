// Package paths says where SeeAll keeps the files it writes.
//
// Everything goes into the operating system's per-user application data folder
// (os.UserConfigDir()/SeeAll — %AppData%\SeeAll on Windows,
// ~/Library/Application Support/SeeAll on macOS, ~/.config/SeeAll on Linux),
// keeping the executable's directory clean of runtime settings, traffic state,
// and logs.
//
// If the per-user folder cannot be resolved or created, Data falls back to the
// folder holding the executable so the app still starts.
package paths

import (
	"os"
	"path/filepath"
)

// dir is where the app writes, worked out once.
var dir string

// Data returns the folder the app keeps its settings, state, and log in,
// creating it if it is not there.
func Data() (string, error) {
	if dir != "" {
		return dir, nil
	}
	var firstErr error
	if base, err := userConfigDir(); err == nil && base != "" {
		next := filepath.Join(base, "SeeAll")
		if err := os.MkdirAll(next, 0o755); err == nil {
			dir = next
			return dir, nil
		} else {
			firstErr = err
		}
	} else {
		firstErr = err
	}
	// Fallback: beside the executable when the OS user config folder is unavailable.
	fallback := besideExecutable()
	if err := os.MkdirAll(fallback, 0o755); err == nil {
		dir = fallback
		return dir, nil
	} else if firstErr == nil {
		firstErr = err
	}
	return "", firstErr
}

// besideExecutable is the folder holding the running executable, used as a
// fallback when the OS user config folder cannot be created.
func besideExecutable() string {
	exe, err := executable()
	if err != nil {
		if wd, err := os.Getwd(); err == nil {
			return wd
		}
		return "."
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// Settings returns the settings file's path.
func Settings() (string, error) {
	d, err := Data()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "seeall.json"), nil
}

// Log returns the log file's path, making its folder.
func Log() (string, error) {
	d, err := Data()
	if err != nil {
		return "", err
	}
	logs := filepath.Join(d, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(logs, "seeall.log"), nil
}

// userConfigDir and executable are replaceable by tests.
var (
	userConfigDir = os.UserConfigDir
	executable    = os.Executable
)

// resetForTest forgets the folder worked out so far, so that a test can make
// the package work it out again.
func resetForTest() { dir = "" }
