package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
	"golang.org/x/crypto/argon2"
)

var (
	ErrUnauthorized = errors.New("authentication failed")
	ErrConfigured   = errors.New("administrator token is already configured")
	ErrRateLimited  = errors.New("too many attempts; retry later")
)

type Session struct {
	Expires time.Time `json:"expires"`
	CSRF    string    `json:"csrf"`
}
type Attempt struct {
	Failures int       `json:"failures"`
	Until    time.Time `json:"until"`
}
type state struct {
	Salt      string             `json:"salt"`
	Hash      string             `json:"hash"`
	Bootstrap string             `json:"bootstrap,omitempty"`
	Sessions  map[string]Session `json:"sessions"`
	Attempts  map[string]Attempt `json:"attempts"`
}
type Manager struct {
	mu    sync.Mutex
	store *store.Store
	data  state
	now   func() time.Time
}

func (s state) clone() state {
	s.Sessions = maps.Clone(s.Sessions)
	s.Attempts = maps.Clone(s.Attempts)
	return s
}

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func derive(token, salt string) string {
	return hex.EncodeToString(argon2.IDKey([]byte(token), []byte(salt), 2, 32*1024, 1, 32))
}

func Open(s *store.Store) (*Manager, string, error) {
	m := &Manager{store: s, now: time.Now}
	err := s.ReadJSON("auth.json", &m.data)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	if m.data.Sessions == nil {
		m.data.Sessions = map[string]Session{}
	}
	if m.data.Attempts == nil {
		m.data.Attempts = map[string]Attempt{}
	}
	code := ""
	if m.data.Hash == "" {
		code = store.Secret()
		m.data.Bootstrap = digest(code)
	}
	if err = m.save(); err != nil {
		return nil, "", err
	}
	return m, code, nil
}
func (m *Manager) save() error      { return m.store.WriteJSON("auth.json", m.data) }
func (m *Manager) NeedsSetup() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.data.Hash == "" }
func validToken(token string) bool  { return len(token) >= 16 && len(token) <= 128 }
func (m *Manager) throttle(peer string) error {
	if a, ok := m.data.Attempts[digest(peer)]; ok && m.now().Before(a.Until) {
		return ErrRateLimited
	}
	return nil
}
func (m *Manager) failure(peer string) error {
	before := m.data.clone()
	key := digest(peer)
	a := m.data.Attempts[key]
	a.Failures++
	if a.Failures >= 5 {
		a.Until = m.now().Add(time.Minute)
	}
	m.data.Attempts[key] = a
	if len(m.data.Attempts) > 1024 {
		for k := range m.data.Attempts {
			if k != key {
				delete(m.data.Attempts, k)
				break
			}
		}
	}
	if err := m.save(); err != nil {
		m.data = before
		return err
	}
	return ErrUnauthorized
}
func (m *Manager) session(peer string) (string, Session, error) {
	before := m.data.clone()
	for k, s := range m.data.Sessions {
		if !m.now().Before(s.Expires) {
			delete(m.data.Sessions, k)
		}
	}
	if len(m.data.Sessions) >= 64 {
		for k := range m.data.Sessions {
			delete(m.data.Sessions, k)
			break
		}
	}
	secret := store.Secret()
	s := Session{Expires: m.now().Add(24 * time.Hour), CSRF: store.Secret()}
	m.data.Sessions[digest(secret)] = s
	delete(m.data.Attempts, digest(peer))
	if err := m.save(); err != nil {
		m.data = before
		return "", Session{}, err
	}
	return secret, s, nil
}
func (m *Manager) Setup(code, token, confirmation, peer string) (string, Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.throttle(peer); err != nil {
		return "", Session{}, err
	}
	if m.data.Hash != "" {
		return "", Session{}, ErrConfigured
	}
	if !validToken(token) || token != confirmation {
		return "", Session{}, errors.New("token must be 16..128 bytes and match confirmation")
	}
	if !equal(digest(code), m.data.Bootstrap) {
		return "", Session{}, m.failure(peer)
	}
	old := m.data.clone()
	m.data.Salt = store.Secret()
	m.data.Hash = derive(token, m.data.Salt)
	m.data.Bootstrap = ""
	secret, s, err := m.session(peer)
	if err != nil {
		m.data = old
	}
	return secret, s, err
}
func (m *Manager) Login(token, peer string) (string, Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.throttle(peer); err != nil {
		return "", Session{}, err
	}
	if !validToken(token) || m.data.Hash == "" || !equal(derive(token, m.data.Salt), m.data.Hash) {
		return "", Session{}, m.failure(peer)
	}
	return m.session(peer)
}
func (m *Manager) Check(secret string) (Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.data.Sessions[digest(secret)]
	return s, ok && m.now().Before(s.Expires)
}
func (m *Manager) Logout(secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := m.data.clone()
	delete(m.data.Sessions, digest(secret))
	if err := m.save(); err != nil {
		m.data = before
		return err
	}
	return nil
}
func (m *Manager) Change(old, new, confirm string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !validToken(new) || new != confirm {
		return errors.New("new token must be 16..128 bytes and match confirmation")
	}
	if !validToken(old) || !equal(derive(old, m.data.Salt), m.data.Hash) {
		return ErrUnauthorized
	}
	before := m.data
	m.data.Salt = store.Secret()
	m.data.Hash = derive(new, m.data.Salt)
	m.data.Sessions = map[string]Session{}
	if err := m.save(); err != nil {
		m.data = before
		return err
	}
	return nil
}
func (m *Manager) Reset() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := m.data
	code := store.Secret()
	m.data = state{Bootstrap: digest(code), Sessions: map[string]Session{}, Attempts: map[string]Attempt{}}
	if err := m.save(); err != nil {
		m.data = before
		return "", err
	}
	return code, nil
}
