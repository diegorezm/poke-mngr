package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"poke-mngr/internal/pokeidle"
)

func TestIsLoopbackAddr(t *testing.T) {
	valid := []string{"127.0.0.1:47890", "localhost:8080", "[::1]:47890"}
	for _, addr := range valid {
		if !IsLoopbackAddr(addr) {
			t.Fatalf("expected %q to be loopback", addr)
		}
	}
	invalid := []string{"0.0.0.0:47890", "192.168.1.10:47890", ":47890", "example.com:80", "bad"}
	for _, addr := range invalid {
		if IsLoopbackAddr(addr) {
			t.Fatalf("expected %q NOT to be loopback", addr)
		}
	}
}

func TestGuardBlocksCrossOriginMutationsAndChecksToken(t *testing.T) {
	srv := New("127.0.0.1:47890", "secret-tok", nil, nil, WithLocalOnly(true))
	called := false
	h := srv.guard(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	// Cross-origin POST must be rejected even with valid token.
	req := httptest.NewRequest(http.MethodPost, "/api/window/toggle", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Authorization", "Bearer secret-tok")
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusForbidden || called {
		t.Fatalf("expected 403 for cross-origin POST, got %d (called=%v)", rec.Code, called)
	}

	// Missing token must be rejected.
	req2 := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec2 := httptest.NewRecorder()
	h(rec2, req2)
	if rec2.Code != http.StatusUnauthorized || called {
		t.Fatalf("expected 401 without token, got %d", rec2.Code)
	}

	// Valid Bearer token without Origin succeeds.
	req3 := httptest.NewRequest(http.MethodPost, "/api/window/toggle", nil)
	req3.Header.Set("Authorization", "Bearer secret-tok")
	rec3 := httptest.NewRecorder()
	h(rec3, req3)
	if rec3.Code != http.StatusOK || !called {
		t.Fatalf("expected 200 with valid token, got %d (called=%v)", rec3.Code, called)
	}
}

func TestBuildStatusResponseAggregatesTelemetry(t *testing.T) {
	snap := pokeidle.TelemetrySnapshot{
		ServerTimeMs: 1700000000000,
		Accounts: []pokeidle.AccountTelemetry{
			{
				ID:      1,
				Nick:    "Ash",
				Enabled: true,
				State:   pokeidle.StateOnline,
				Gold:    1000,
				Orbs:    50,
				Hunt:    pokeidle.HuntTelemetry{Name: "Cerulean", GoldPerHour: 2000, XPPerHour: 5000, KillsPerHour: 120},
				Session: pokeidle.SessionTelemetry{ShiniesSeen: 2, ShiniesCaught: 1},
				Pass:    pokeidle.PassSnapshot{CanClaim: true},
			},
			{
				ID:      2,
				Nick:    "Misty",
				Enabled: true,
				State:   pokeidle.StateBlocked,
				Block:   &pokeidle.BlockInfo{Kind: "invalid", Detail: "Sessão expirada"},
			},
		},
	}

	st := BuildStatusResponse(snap, true)
	if st.Online != 1 || st.Total != 2 || !st.HasAlert {
		t.Fatalf("unexpected status summary: %+v", st)
	}
	if st.PassesReady != 1 || st.SessionShiniesSeen != 2 || st.SessionShiniesCaught != 1 {
		t.Fatalf("unexpected pass/shiny totals: %+v", st)
	}
	if st.TotalGold != 1000 || st.TotalGoldPerHour != 2000 || !st.DesktopAvailable {
		t.Fatalf("unexpected totals: %+v", st)
	}
	if st.Accounts[1].BlockDetail != "Sessão expirada" {
		t.Fatalf("expected block detail propagated, got %q", st.Accounts[1].BlockDetail)
	}
}
