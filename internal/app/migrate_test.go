package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSettingsMoveFromTheOldFolder checks the one thing a change of location
// can get wrong: an upgrade loses the settings (and daily traffic) the user
// had beside the executable, because the OS data folder is empty and nothing
// looked in the old one.
func TestSettingsMoveFromTheOldFolder(t *testing.T) {
	exeDir := t.TempDir()
	previous := executablePath
	executablePath = func() (string, error) { return filepath.Join(exeDir, "SeeAll.exe"), nil }
	t.Cleanup(func() { executablePath = previous })

	// A settings file and daily traffic file left beside the executable.
	faint := 0.5
	legacy := fileState{
		Version: 1,
		Instances: []savedEntry{
			{PluginID: "system", Name: "本机", Settings: map[string]string{"gpu": "1234"}},
		},
	}
	legacy.UI.Opacity = &faint

	old := filepath.Join(exeDir, "seeall.json")
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, data, 0o644); err != nil {
		t.Fatal(err)
	}
	oldTraffic := filepath.Join(exeDir, "traffic.json")
	if err := os.WriteFile(oldTraffic, []byte(`{"date":"2026-12-08","rx":123,"tx":456}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// A fresh OS user data folder.
	newDir := t.TempDir()
	h := NewHost(newDir)
	h.AdoptLegacySettings()
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	if got := h.PanelOpacity(); got != faint {
		t.Errorf("panel opacity = %v, want the old file's %v", got, faint)
	}
	if got := h.Instance("system").Settings().Get("gpu"); got != "1234" {
		t.Errorf("the GPU choice = %q, want the old file's 1234", got)
	}
	if _, err := os.Stat(old + ".migrated"); err != nil {
		t.Errorf("the old settings file was not moved aside: %v", err)
	}
	if _, err := os.Stat(oldTraffic + ".migrated"); err != nil {
		t.Errorf("the old traffic file was not moved aside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newDir, "traffic.json")); err != nil {
		t.Errorf("traffic.json was not copied to the new data folder: %v", err)
	}
}

// TestANewFileWinsOverTheOldOne keeps the move from resurrecting settings the
// user has since changed in the new place.
func TestANewFileWinsOverTheOldOne(t *testing.T) {
	exeDir := t.TempDir()
	previous := executablePath
	executablePath = func() (string, error) { return filepath.Join(exeDir, "SeeAll.exe"), nil }
	t.Cleanup(func() { executablePath = previous })

	old := filepath.Join(exeDir, "seeall.json")
	stale := fileState{Version: 1, Instances: []savedEntry{
		{PluginID: "system", Name: "本机", Settings: map[string]string{"gpu": "1234"}},
	}}
	data, _ := json.Marshal(stale)
	if err := os.WriteFile(old, data, 0o644); err != nil {
		t.Fatal(err)
	}

	// The new place already has a file of its own, which is the only thing
	// the app should read.
	dir := t.TempDir()
	current := fileState{Version: 1, Instances: []savedEntry{
		{PluginID: "system", Name: "本机", Settings: map[string]string{"gpu": "9999"}},
	}}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "seeall.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	h := NewHost(dir)
	h.AdoptLegacySettings()
	if err := h.Load(); err != nil {
		t.Fatal(err)
	}
	h.Stop()

	if got := h.Instance("system").Settings().Get("gpu"); got != "9999" {
		t.Errorf("the GPU choice = %q, want the new file's 9999", got)
	}
}

// TestEveryPluginRunsWhateverTheFileSays is what "these are found by
// themselves" means: a file that lists one monitor, or none at all, still gets
// every plugin the app has. The file is where the settings live, not a list of
// what to run — a machine whose file predates a plugin must gain it, not miss
// it forever.
func TestEveryPluginRunsWhateverTheFileSays(t *testing.T) {
	files := []fileState{
		{Version: 1, Instances: []savedEntry{{PluginID: "mouse", Name: "鼠标"}}},
		{Version: 1},
	}
	for i, state := range files {
		dir := t.TempDir()
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "seeall.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		h := NewHost(dir)
		if err := h.Load(); err != nil {
			t.Fatal(err)
		}
		h.Stop()
		for _, id := range []string{"mouse", "system"} {
			if h.Instance(id) == nil {
				t.Errorf("file %d: %q does not run: %v", i, id, h.Instances())
			}
		}
	}
}
