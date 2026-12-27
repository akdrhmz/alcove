package docker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateChecksLiveNames(t *testing.T) {
	base := t.TempDir()
	cm := NewComposeManager(base, NewClient("", true))
	for _, name := range []string{"media", "jellyfin", "backup"} {
		if _, _, err := cm.CreateCompose(t.Context(), name, "services: {}", true); !errors.Is(err, ErrProjectExists) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(base, name)); !os.IsNotExist(err) {
			t.Errorf("unexpected project directory: %s", name)
		}
	}
	if _, _, err := cm.CreateCompose(t.Context(), "media", "services: {}", false); !errors.Is(err, ErrProjectExists) {
		t.Error("draft would shadow an external project")
	}
	if _, _, err := cm.CreateCompose(t.Context(), "fresh", "services: {}", true); err != nil {
		t.Fatal(err)
	}
	if _, err := cm.RunAction(t.Context(), "fresh", "create"); !errors.Is(err, ErrProjectExists) {
		t.Fatal("create must not be an action on an existing stack")
	}
	cm = NewComposeManager(base, NewClient(filepath.Join(base, "missing.sock"), false))
	if _, _, err := cm.CreateCompose(t.Context(), "trial", "services: {}", true); err == nil {
		t.Fatal("started without checking the engine")
	}
	if _, _, err := cm.CreateCompose(t.Context(), "trial", "services: {}", false); err == nil {
		t.Fatal("reserved a draft without checking the engine")
	}
	if _, err := os.Stat(filepath.Join(base, "trial")); !os.IsNotExist(err) {
		t.Fatal("failed check left a project behind")
	}
}
