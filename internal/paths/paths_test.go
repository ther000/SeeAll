package paths

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// dataDir calls Data and fails the test when it reports an error.
func dataDir(t *testing.T) string {
	t.Helper()
	dir, err := Data()
	if err != nil {
		t.Fatalf("Data(): %v", err)
	}
	return dir
}

// fakeUserConfig points userConfigDir at dir for the rest of the test.
func fakeUserConfig(t *testing.T, dir string) {
	t.Helper()
	previous := userConfigDir
	userConfigDir = func() (string, error) { return dir, nil }
	resetForTest()
	t.Cleanup(func() {
		userConfigDir = previous
		resetForTest()
	})
}

// fakeExec puts the executable in dir for the rest of the test.
func fakeExec(t *testing.T, dir string) {
	t.Helper()
	previous := executable
	executable = func() (string, error) { return filepath.Join(dir, "SeeAll.exe"), nil }
	resetForTest()
	t.Cleanup(func() {
		executable = previous
		resetForTest()
	})
}

// TestDataIsInUserConfigDir checks that runtime data lands in the OS per-user
// application data folder (UserConfigDir/SeeAll) rather than beside the exe.
func TestDataIsInUserConfigDir(t *testing.T) {
	cfgBase := t.TempDir()
	exeDir := t.TempDir()
	fakeUserConfig(t, cfgBase)
	fakeExec(t, exeDir)

	want := filepath.Join(cfgBase, "SeeAll")
	if got := dataDir(t); got != want {
		t.Errorf("Data() = %q, want %q", got, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("data folder %q was not created: %v", want, err)
	}
}

// TestSettingsAndLogAreInThatFolder checks the two files land where Data says,
// and that the log's own folder is made rather than assumed.
func TestSettingsAndLogAreInThatFolder(t *testing.T) {
	cfgBase := t.TempDir()
	fakeUserConfig(t, cfgBase)
	wantDir := filepath.Join(cfgBase, "SeeAll")

	settings, err := Settings()
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Dir(settings); got != wantDir {
		t.Errorf("settings live in %q, want %q", got, wantDir)
	}
	if base := filepath.Base(settings); base != "seeall.json" {
		t.Errorf("settings file is %q", base)
	}

	logPath, err := Log()
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Dir(logPath); got != filepath.Join(wantDir, "logs") {
		t.Errorf("the log is in %q, want %q", got, filepath.Join(wantDir, "logs"))
	}
	if info, err := os.Stat(filepath.Dir(logPath)); err != nil || !info.IsDir() {
		t.Errorf("the log's folder was not made: %v", err)
	}
}

// TestDataIsWorkedOutOnce keeps a caller from asking the OS about the folder
// on every call.
func TestDataIsWorkedOutOnce(t *testing.T) {
	cfgBase := t.TempDir()
	fakeUserConfig(t, cfgBase)

	first := dataDir(t)
	userConfigDir = func() (string, error) { return t.TempDir(), nil }
	if second := dataDir(t); second != first {
		t.Errorf("Data() changed after a second call: %q then %q", first, second)
	}
}

// TestUserConfigUnavailableFallsBackToExeDir checks that when the OS user
// config folder cannot be resolved or created, Data falls back beside the exe.
func TestUserConfigUnavailableFallsBackToExeDir(t *testing.T) {
	exeDir := t.TempDir()
	fakeExec(t, exeDir)

	previous := userConfigDir
	userConfigDir = func() (string, error) { return "", errors.New("no home") }
	resetForTest()
	t.Cleanup(func() {
		userConfigDir = previous
		resetForTest()
	})

	if got := dataDir(t); got != exeDir {
		t.Errorf("fallback Data() = %q, want exe dir %q", got, exeDir)
	}
}
