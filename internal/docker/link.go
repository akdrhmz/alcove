package docker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const linkPrefix = ".alcove-link-"

var errSelection = errors.New("proje değişmiş veya bağlı; listeyi yenileyip yeniden seç")

// Treat the working directory as an opaque label. Never access a path from Docker.
// Recreating a container invalidates the selection, unlike stopping or starting it.
func externalIdentity(engine, name string, containers []Container) (string, string) {
	var dir string
	var ids []string
	for _, c := range containers {
		if c.ComposeProject != name {
			continue
		}
		d := c.Labels["com.docker.compose.project.working_dir"]
		if d == "" || !filepath.IsAbs(d) || (dir != "" && dir != d) || c.ID == "" || c.ComposeService == "" {
			return "", ""
		}
		dir = d
		ids = append(ids, c.ID)
	}
	if engine == "" || len(ids) == 0 {
		return "", ""
	}
	sort.Strings(ids)
	return revision([]byte(strings.Join(append([]string{engine, name, dir}, ids...), "\x00"))), dir
}

func (m *ComposeManager) linkPath(name string) string {
	return filepath.Join(m.stacksDir, linkPrefix+name+".json")
}

func (m *ComposeManager) externalLinks(ctx context.Context, entries []os.DirEntry, stacks map[string]*Stack, containers []Container, readErr error) {
	if m.client.demoMode {
		return
	}
	// Keep missing links removable even when Docker is unavailable.
	for _, e := range entries {
		file := e.Name()
		if !strings.HasPrefix(file, linkPrefix) || !strings.HasSuffix(file, ".json") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(file, linkPrefix), ".json")
		if !ValidStackName(name) {
			continue
		}
		// A local directory appearing later must not turn a link into ownership.
		st := stacks[name]
		if st == nil {
			stacks[name] = &Stack{Name: name}
		} else if st.Managed {
			st.Managed, st.ComposePath, st.HasDraft, st.Install = false, "", false, nil
		}
	}
	var engine string
	checked := false
	for name, st := range stacks {
		if st.Managed || !ValidStackName(name) {
			continue
		}
		if !checked && readErr == nil {
			engine = m.engineID(ctx)
			checked = true
		}
		token, dir := externalIdentity(engine, name, containers)
		rec, ok := readReceipt(m.linkPath(name), name)
		if !ok {
			if st.Total == 0 {
				delete(stacks, name)
			} else {
				st.Selection = token
			}
			continue
		}
		st.Install = &Installation{Origin: rec.Origin, ID: rec.ID, Status: "unknown", External: true}
		st.WebPort = 0
		if engine == "" || engine != rec.Engine {
			continue
		}
		switch {
		case st.Total == 0:
			// Docker engine is reachable and confirms the project is gone:
			// prune its store link automatically so Store and Docker Studio
			// do not keep a ghost record. If another writer holds the lock,
			// leave it missing for the next refresh rather than block.
			if m.pruneLinkReceipt(name) {
				delete(stacks, name)
				continue
			}
			st.Install.Status = "missing"
		case token != rec.Revision:
			st.Install.Status = "changed"
		default:
			st.Install.Status = projectStatus(st, dir, containers)
		}
	}
}

// A link changes Alcove metadata only. No project directory or Compose action.
func (m *ComposeManager) Link(ctx context.Context, name, selection string, origin Origin) error {
	if !ValidStackName(name) || selection == "" || m.client.demoMode {
		return errSelection
	}
	if !m.writeMu.TryLock() {
		return errBusy
	}
	defer m.writeMu.Unlock()
	if _, err := os.Lstat(filepath.Join(m.stacksDir, name)); !errors.Is(err, os.ErrNotExist) {
		return errSelection
	}
	containers, err := m.client.Containers(ctx)
	if err != nil {
		return errSelection
	}
	engine := m.engineID(ctx)
	if token, _ := externalIdentity(engine, name, containers); token != selection {
		return errSelection
	}
	return writeReceipt(m.linkPath(name), receipt{origin, rand.Text(), engine, name, selection})
}

func (m *ComposeManager) pruneLinkReceipt(name string) bool {
	if !m.writeMu.TryLock() {
		return false
	}
	defer m.writeMu.Unlock()
	err := os.Remove(m.linkPath(name))
	return err == nil || errors.Is(err, os.ErrNotExist)
}

func (m *ComposeManager) Unlink(name, id string) error {
	if !ValidStackName(name) || id == "" {
		return errSelection
	}
	if !m.writeMu.TryLock() {
		return errBusy
	}
	defer m.writeMu.Unlock()
	file := m.linkPath(name)
	if rec, ok := readReceipt(file, name); !ok || rec.ID != id {
		return errSelection
	}
	return os.Remove(file)
}

func readReceipt(file, name string) (receipt, bool) {
	var rec receipt
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return rec, false
	}
	data, err := os.ReadFile(file)
	ok := err == nil && json.Unmarshal(data, &rec) == nil && rec.ID != "" && rec.Project == name
	return rec, ok
}
