package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryCodesSetupRedeemAndRotation(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldSess, codes, err := st.SetupAdminWithRecovery("admin", "initial-pass")
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != recoveryCodeCount {
		t.Fatalf("codes=%d", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if len(normalizeRecoveryCode(c)) != 32 || seen[c] {
			t.Fatalf("bad/duplicate code %q", c)
		}
		seen[c] = true
	}
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codes {
		if strings.Contains(string(raw), c) || strings.Contains(string(raw), normalizeRecoveryCode(c)) {
			t.Fatal("plaintext recovery code persisted")
		}
	}
	if st.RecoveryCodeCount() != recoveryCodeCount {
		t.Fatal("unexpected recovery count")
	}
	if _, _, err := st.RedeemRecoveryCode("admin", "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF-GGGG-HHHH", "newpass1"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("wrong code err=%v", err)
	}
	if st.RecoveryCodeCount() != recoveryCodeCount {
		t.Fatal("wrong code consumed codes")
	}
	newSess, newCodes, err := st.RedeemRecoveryCode("ADMIN", strings.ToLower(codes[0]), "newpass1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.ValidateSession(oldSess.Token); ok {
		t.Fatal("old session survived recovery")
	}
	if _, ok := st.ValidateSession(newSess.Token); !ok {
		t.Fatal("new recovery session missing")
	}
	if _, err := st.Login("admin", "initial-pass"); err == nil {
		t.Fatal("old password still works")
	}
	if _, err := st.Login("admin", "newpass1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RedeemRecoveryCode("admin", codes[0], "otherpass"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("used code accepted: %v", err)
	}
	if len(newCodes) != recoveryCodeCount || newCodes[0] == codes[0] {
		t.Fatal("codes not rotated")
	}
}

func TestRegenerateRecoveryCodesAndCLIReset(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := st.SetupAdminWithRecovery("admin", "initial-pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RegenerateRecoveryCodes("wrong"); err == nil {
		t.Fatal("wrong password regenerated codes")
	}
	codes, err := st.RegenerateRecoveryCodes("initial-pass")
	if err != nil || len(codes) != recoveryCodeCount {
		t.Fatalf("regenerate: %v %d", err, len(codes))
	}
	if _, err := st.ResetAdminPasswordCLI("other", "cli-pass"); err == nil {
		t.Fatal("wrong user reset accepted")
	}
	cliCodes, err := st.ResetAdminPasswordCLI("ADMIN", "cli-pass")
	if err != nil || len(cliCodes) != recoveryCodeCount {
		t.Fatalf("cli reset: %v %d", err, len(cliCodes))
	}
	if _, ok := st.ValidateSession(sess.Token); ok {
		t.Fatal("session survived CLI reset")
	}
	if _, err := st.Login("admin", "cli-pass"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RedeemRecoveryCode("admin", codes[0], "next-pass"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("old code survived CLI reset: %v", err)
	}
}

func TestAcquireDataLockExcludesSecondProcessLock(t *testing.T) {
	dir := t.TempDir()
	unlock, err := AcquireDataLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireDataLock(dir); !errors.Is(err, ErrDataLocked) {
		t.Fatalf("second lock err=%v", err)
	}
	unlock()
	unlock2, err := AcquireDataLock(dir)
	if err != nil {
		t.Fatalf("relock: %v", err)
	}
	unlock2()
}

func TestMemberRegenerateRecoveryCodes(t *testing.T) {
	st := newFamilyTestStore(t)
	if _, err := st.CreateFamilyUser("pelin", "pelin-pass-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	first, err := st.Login("pelin", "pelin-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := st.CompleteFirstPassword("pelin", first.Token, "pelin-pass-1", "pelin-pass-2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RegenerateRecoveryCodesForUser("pelin", "wrong-pass"); err == nil {
		t.Fatal("wrong current password accepted")
	}
	if got := st.RecoveryCodeCountFor("pelin"); got != recoveryCodeCount {
		t.Fatalf("member recovery count=%d", got)
	}
	newCodes, err := st.RegenerateRecoveryCodesForUser("PELIN", "pelin-pass-2")
	if err != nil {
		t.Fatalf("member regenerate: %v", err)
	}
	if len(newCodes) != recoveryCodeCount || newCodes[0] == codes[0] {
		t.Fatalf("codes not rotated: %v", newCodes)
	}
	if n := st.RecoveryCodeCountFor("pelin"); n != recoveryCodeCount {
		t.Fatalf("count after regenerate=%d", n)
	}
	if _, err := st.Login("pelin", "pelin-pass-2"); err != nil {
		t.Fatalf("password changed by regenerate: %v", err)
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", codes[0], "pelin-pass-4"); !errors.Is(err, ErrRecoveryCodeInvalid) {
		t.Fatalf("old code should be invalid after regenerate, got %v", err)
	}
	if _, _, err := st.RedeemRecoveryCode("pelin", newCodes[0], "pelin-pass-4"); err != nil {
		t.Fatalf("new code rejected: %v", err)
	}
}
