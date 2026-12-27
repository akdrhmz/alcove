package store

import (
	"testing"
	"time"
)

func TestActiveSessionCountCountsOnlyRecentlySeenUnlocked(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetupAdmin("admin", "correct-horse-99"); err != nil {
		t.Fatal(err)
	}
	l1, err := st.Login("admin", "correct-horse-99")
	if err != nil {
		t.Fatal(err)
	}
	l2, err := st.Login("admin", "correct-horse-99")
	if err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	// Setup session is old; l2 is locked; only l1 remains open and recent.
	st.state.Sessions[0].LastSeenAt = time.Now().Add(-5 * time.Minute)
	for i := range st.state.Sessions {
		if st.state.Sessions[i].Token == l2.Token {
			st.state.Sessions[i].Locked = true
		}
	}
	st.mu.Unlock()
	if got := st.ActiveSessionCount(); got != 1 {
		t.Fatalf("ActiveSessionCount = %d, want 1", got)
	}
	// Expired sessions never count even if they have a recent timestamp.
	st.mu.Lock()
	for i := range st.state.Sessions {
		if st.state.Sessions[i].Token == l1.Token {
			st.state.Sessions[i].ExpiresAt = time.Now().Add(-time.Minute)
		}
	}
	st.mu.Unlock()
	if got := st.ActiveSessionCount(); got != 0 {
		t.Fatalf("ActiveSessionCount after expiry = %d, want 0", got)
	}
}
