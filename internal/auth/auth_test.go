package auth

import (
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestPersistenceFailurePreservesInMemoryAuthentication(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, code, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	key, _, err := m.Setup(code, "fixture-admin-token", "fixture-admin-token", "local")
	if err != nil {
		t.Fatal(err)
	}
	before := m.data.clone()
	// Replacing the file with a directory makes atomic persistence fail on all platforms.
	if err = os.Rename(s.Path("auth.json"), s.Path("auth.saved")); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(s.Path("auth.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = m.Logout(key); err == nil {
		t.Fatal("storage failure ignored")
	}
	if _, ok := m.Check(key); !ok {
		t.Fatal("failed logout revoked memory-only session")
	}
	if _, _, err = m.Login("fixture-admin-token", "local"); err == nil {
		t.Fatal("storage failure ignored on login")
	}
	if !reflect.DeepEqual(m.data, before) {
		t.Fatal("failed login changed sessions")
	}
	if _, _, err = m.Login("invalid-token-fixture", "local"); err == nil {
		t.Fatal("storage failure ignored on attempt")
	}
	if !reflect.DeepEqual(m.data, before) {
		t.Fatal("failed attempt changed throttle state")
	}
}

func TestSetupRaceLoginRotationAndPersistence(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, code, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	if !m.NeedsSetup() || len(code) != 64 {
		t.Fatal("bootstrap missing")
	}
	if _, _, err = m.Setup("wrong", "a-long-admin-token", "a-long-admin-token", "bad"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := m.Setup(code, "a-long-admin-token", "a-long-admin-token", "good")
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			} else if !errors.Is(err, ErrConfigured) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("setup succeeded %d times", successes)
	}
	key, session, err := m.Login("a-long-admin-token", "login")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Check(key); !ok || session.CSRF == "" {
		t.Fatal("invalid session")
	}
	reopened, newCode, err := Open(s)
	if err != nil || newCode != "" {
		t.Fatalf("reopen: %q %v", newCode, err)
	}
	if _, ok := reopened.Check(key); !ok {
		t.Fatal("session not persistent")
	}
	if err = m.Change("a-long-admin-token", "replacement-admin-token", "replacement-admin-token"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Check(key); ok {
		t.Fatal("old session survived rotation")
	}
	if _, _, err = m.Login("a-long-admin-token", "login"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("old token accepted")
	}
	if _, _, err = m.Login("replacement-admin-token", "login"); err != nil {
		t.Fatal(err)
	}
	reset, err := m.Reset()
	if err != nil || reset == code || !m.NeedsSetup() {
		t.Fatal("reset failed")
	}
}
func TestRateLimitAndExpiration(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, code, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.now = func() time.Time { return now }
	for range 5 {
		_, _, _ = m.Login("invalid-token-attempt", "peer")
	}
	if _, _, err = m.Setup(code, "test-admin-token-123", "test-admin-token-123", "peer"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
	now = now.Add(2 * time.Minute)
	key, _, err := m.Setup(code, "test-admin-token-123", "test-admin-token-123", "peer")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(25 * time.Hour)
	if _, ok := m.Check(key); ok {
		t.Fatal("expired session accepted")
	}
}
