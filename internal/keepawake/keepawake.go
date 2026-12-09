package keepawake

import "sync"

// Manager prevents OS sleep/idle suspension while active (Windows, Linux, macOS).
type Manager struct {
	mu     sync.Mutex
	active bool
	stopFn func()
}

func New() *Manager {
	return &Manager{}
}

func (m *Manager) SetEnabled(enabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if enabled == m.active {
		return
	}
	if enabled {
		m.stopFn = acquirePlatform()
		m.active = true
	} else {
		if m.stopFn != nil {
			m.stopFn()
			m.stopFn = nil
		}
		m.active = false
	}
}

func (m *Manager) Stop() {
	m.SetEnabled(false)
}
