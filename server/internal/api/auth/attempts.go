package auth

import (
	"sync"
	"time"
)

// After failureLimit wrong passwords from one client within failureWindow,
// that client may not try again for lockDuration. A successful login clears
// its count.
const (
	failureLimit  = 5
	failureWindow = 15 * time.Minute
	lockDuration  = time.Minute
)

type attempt struct {
	failures    int
	first       time.Time
	lockedUntil time.Time
}

type loginAttempts struct {
	mu      sync.Mutex
	clients map[string]*attempt
	now     func() time.Time
}

func newLoginAttempts() *loginAttempts {
	return &loginAttempts{clients: map[string]*attempt{}, now: time.Now}
}

// blocked returns the whole seconds client still has to wait (0: may try).
func (l *loginAttempts) blocked(client string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.clients[client]
	if a == nil {
		return 0
	}
	wait := a.lockedUntil.Sub(l.now())
	if wait <= 0 {
		return 0
	}
	return int((wait + time.Second - 1) / time.Second)
}

// failed records a wrong password and reports whether it locked the client.
func (l *loginAttempts) failed(client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	// Entries end with their window; dropping them here keeps the map to the
	// clients that failed recently.
	for key, a := range l.clients {
		if now.Sub(a.first) > failureWindow && now.After(a.lockedUntil) {
			delete(l.clients, key)
		}
	}
	a := l.clients[client]
	if a == nil {
		a = &attempt{first: now}
		l.clients[client] = a
	}
	a.failures++
	if a.failures >= failureLimit {
		a.lockedUntil = now.Add(lockDuration)
		a.failures, a.first = 0, now
		return true
	}
	return false
}

func (l *loginAttempts) succeeded(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client)
}
