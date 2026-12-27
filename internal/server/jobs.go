package server

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxJobs        = 40
	maxJobOutBytes = 32 << 10 // 32 KiB
)

type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`     // install | stack-up | stack-update | stack-down | stack-start | prune | other
	Title      string    `json:"title"`    // ör. "Jellyfin kuruluyor", "adguard: update"
	Target     string    `json:"target"`   // stack/app adı
	Status     string    `json:"status"`   // running | done | error
	Progress   int       `json:"progress"` // -1 (belirsiz) veya 0..100
	Output     string    `json:"output"`   // canlı/son çıktı (maks 32 KiB)
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

type JobManager struct {
	mu   sync.Mutex
	jobs []Job
}

func NewJobManager() *JobManager {
	return &JobManager{jobs: make([]Job, 0, maxJobs)}
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "job-" + hex.EncodeToString(b[:])
}

func capTailBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := s[len(s)-limit:]
	for len(cut) > 0 && !utf8.RuneStart(cut[0]) {
		cut = cut[1:]
	}
	return cut
}

func (m *JobManager) Start(kind, title, target string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := newJobID()
	j := Job{
		ID:        id,
		Kind:      strings.TrimSpace(kind),
		Title:     strings.TrimSpace(title),
		Target:    strings.TrimSpace(target),
		Status:    "running",
		Progress:  -1,
		StartedAt: time.Now().UTC(),
	}
	if j.Kind == "" {
		j.Kind = "other"
	}
	m.jobs = append(m.jobs, j)
	m.trimLocked()
	return id
}

func (m *JobManager) AppendOutput(id, chunk string) {
	if id == "" || chunk == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.jobs) - 1; i >= 0; i-- {
		if m.jobs[i].ID == id {
			m.jobs[i].Output = capTailBytes(m.jobs[i].Output+chunk, maxJobOutBytes)
			return
		}
	}
}

func (m *JobManager) SetProgress(id string, pct int) {
	if id == "" {
		return
	}
	if pct < 0 {
		pct = -1
	} else if pct > 100 {
		pct = 100
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.jobs) - 1; i >= 0; i-- {
		if m.jobs[i].ID == id {
			m.jobs[i].Progress = pct
			return
		}
	}
}

func (m *JobManager) Finish(id, output string, err error) {
	if id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.jobs) - 1; i >= 0; i-- {
		if m.jobs[i].ID == id {
			if output != "" {
				m.jobs[i].Output = capTailBytes(output, maxJobOutBytes)
			}
			m.jobs[i].Progress = 100
			m.jobs[i].FinishedAt = time.Now().UTC()
			if err != nil {
				m.jobs[i].Status = "error"
				m.jobs[i].Error = err.Error()
			} else {
				m.jobs[i].Status = "done"
				m.jobs[i].Error = ""
			}
			return
		}
	}
}

func (m *JobManager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for i := len(m.jobs) - 1; i >= 0; i-- {
		out = append(out, m.jobs[i])
	}
	return out
}

func (m *JobManager) ClearFinished() {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		if j.Status == "running" {
			kept = append(kept, j)
		}
	}
	m.jobs = kept
}

func (m *JobManager) trimLocked() {
	for len(m.jobs) > maxJobs {
		dropIdx := -1
		for i, j := range m.jobs {
			if j.Status != "running" {
				dropIdx = i
				break
			}
		}
		if dropIdx == -1 {
			dropIdx = 0
		}
		m.jobs = append(m.jobs[:dropIdx], m.jobs[dropIdx+1:]...)
	}
}
