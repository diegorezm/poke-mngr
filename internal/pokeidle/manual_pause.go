package pokeidle

import (
	"sync"
	"time"
)

// ManualPauseSnapshot exposes selective manual pauses triggered when the user
// interacts directly with the game inside the embedded Deck Visual (Bridge).
type ManualPauseSnapshot struct {
	HuntPaused     bool   `json:"huntPaused"`
	HuntSlug       string `json:"huntSlug,omitempty"`
	TeamUntilMs    int64  `json:"teamUntilMs,omitempty"`
	CenterUntilMs  int64  `json:"centerUntilMs,omitempty"`
	AutoUntilMs    int64  `json:"autoUntilMs,omitempty"`
	AnyActive      bool   `json:"anyActive"`
}

// ManualPauseTracker tracks selective pauses so automation never fights the user
// when they take manual control via Bridge.
type ManualPauseTracker struct {
	mu          sync.RWMutex
	huntPaused  bool
	huntSlug    string
	teamUntil   time.Time
	centerUntil time.Time
	autoUntil   time.Time
}

func NewManualPauseTracker() *ManualPauseTracker {
	return &ManualPauseTracker{}
}

// NoteUserAction inspects a WS frame sent by the user from the Bridge WebView
// and pauses only the corresponding automation subsystem.
func (mp *ManualPauseTracker) NoteUserAction(frameType string, payload map[string]any) bool {
	now := time.Now()
	mp.mu.Lock()
	defer mp.mu.Unlock()

	switch frameType {
	case "hunt.select":
		slug := asString(payload["slug"])
		mp.huntPaused = true
		if slug != "" {
			mp.huntSlug = slug
		}
		mp.centerUntil = time.Time{}
		return true
	case "team.active", "team.move", "pokemon.evoluir", "pokemon.mega":
		mp.teamUntil = now.Add(15 * time.Minute)
		return true
	case "centro.ir":
		mp.centerUntil = now.Add(15 * time.Minute)
		return true
	case "auto.set", "shop.autoVendaDepot", "shop.autoColecao":
		mp.autoUntil = now.Add(30 * time.Minute)
		return true
	}
	return false
}

// Clear resets a specific pause scope ("hunt", "team", "center", "auto", or "all").
func (mp *ManualPauseTracker) Clear(scope string) {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	switch scope {
	case "hunt":
		mp.huntPaused = false
		mp.huntSlug = ""
	case "team":
		mp.teamUntil = time.Time{}
	case "center":
		mp.centerUntil = time.Time{}
	case "auto":
		mp.autoUntil = time.Time{}
	default: // "all" or empty
		mp.huntPaused = false
		mp.huntSlug = ""
		mp.teamUntil = time.Time{}
		mp.centerUntil = time.Time{}
		mp.autoUntil = time.Time{}
	}
}

func (mp *ManualPauseTracker) IsHuntPaused() bool {
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	return mp.huntPaused || time.Now().Before(mp.centerUntil)
}

func (mp *ManualPauseTracker) IsTeamPaused() bool {
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	return time.Now().Before(mp.teamUntil)
}

func (mp *ManualPauseTracker) IsAutoPaused() bool {
	mp.mu.RLock()
	defer mp.mu.RUnlock()
	return time.Now().Before(mp.autoUntil)
}

func (mp *ManualPauseTracker) Snapshot() ManualPauseSnapshot {
	now := time.Now()
	mp.mu.RLock()
	defer mp.mu.RUnlock()

	snap := ManualPauseSnapshot{
		HuntPaused: mp.huntPaused,
		HuntSlug:   mp.huntSlug,
	}
	if now.Before(mp.teamUntil) {
		snap.TeamUntilMs = mp.teamUntil.UnixMilli()
	}
	if now.Before(mp.centerUntil) {
		snap.CenterUntilMs = mp.centerUntil.UnixMilli()
	}
	if now.Before(mp.autoUntil) {
		snap.AutoUntilMs = mp.autoUntil.UnixMilli()
	}
	snap.AnyActive = snap.HuntPaused || snap.TeamUntilMs > 0 || snap.CenterUntilMs > 0 || snap.AutoUntilMs > 0
	return snap
}
