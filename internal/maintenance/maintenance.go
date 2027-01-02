package maintenance

import (
	"errors"
	"sync"
)

var ErrBusy = errors.New("wait for active work or maintenance to finish")

// Coordinator keeps immutable-data users alive until an exclusive operation ends.
// Acquisition never waits, so callers may safely hold their own manager locks.
type Coordinator struct {
	mu        sync.Mutex
	users     int
	exclusive string
}

func (c *Coordinator) Work() (func(), error) {
	if c == nil {
		return func() {}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exclusive != "" {
		return nil, ErrBusy
	}
	c.users++
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); c.users--; c.mu.Unlock() }) }, nil
}

// WorkRepair grants a lease to the named repair while its exclusive
// maintenance operation is active. All other work remains excluded.
func (c *Coordinator) WorkRepair(name string) (func(), error) {
	if c == nil {
		return func() {}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if name == "" || c.exclusive != name {
		return nil, ErrBusy
	}
	c.users++
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); c.users--; c.mu.Unlock() }) }, nil
}

func (c *Coordinator) Start(name string) (func(), error) {
	if c == nil {
		return func() {}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.users > 0 || c.exclusive != "" {
		return nil, ErrBusy
	}
	c.exclusive = name
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); c.exclusive = ""; c.mu.Unlock() }) }, nil
}

func (c *Coordinator) Busy() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exclusive != ""
}
