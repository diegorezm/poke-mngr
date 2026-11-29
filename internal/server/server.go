package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"poke-mngr/internal/config"
	"poke-mngr/internal/pokeidle"
)

// DesktopActions exposes desktop-only operations (window, deck, external theme)
// when Server is embedded inside the Wails app. Nil in headless cmd/server mode.
type DesktopActions interface {
	ShowWindow()
	HideWindow()
	ToggleWindow()
	OpenAllDeck() error
	CloseAllDeck()
	ReloadExternalTheme() (bool, error)
}

// Option customizes a Server instance.
type Option func(*Server)

func WithDesktopActions(a DesktopActions) Option {
	return func(s *Server) { s.desktop = a }
}

func WithLocalOnly(localOnly bool) Option {
	return func(s *Server) { s.localOnly = localOnly }
}

// IsLoopbackAddr reports whether host:port binds strictly to loopback (localhost / 127.0.0.0/8 / ::1).
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// StatusAccount is a compact per-account summary for status bars, Pokédex cards, and scripts.
type StatusAccount struct {
	ID            int     `json:"id"`
	Nick          string  `json:"nick"`
	State         string  `json:"state"`
	Enabled       bool    `json:"enabled"`
	Level         int     `json:"level"`
	Gold          int64   `json:"gold"`
	Orbs          int64   `json:"orbs"`
	PokemonName   string  `json:"pokemonName,omitempty"`
	PokemonLevel  int     `json:"pokemonLevel,omitempty"`
	PokemonHP     int     `json:"pokemonHp,omitempty"`
	PokemonMaxHP  int     `json:"pokemonMaxHp,omitempty"`
	PokemonShiny  bool    `json:"pokemonShiny,omitempty"`
	HuntSlug      string  `json:"huntSlug,omitempty"`
	HuntName      string  `json:"huntName,omitempty"`
	KillsPerHour  float64 `json:"killsPerHour"`
	XPPerHour     float64 `json:"xpPerHour"`
	GoldPerHour   float64 `json:"goldPerHour"`
	BallName      string  `json:"ballName,omitempty"`
	BallStock     int     `json:"ballStock"`
	PotionName    string  `json:"potionName,omitempty"`
	PotionStock   int     `json:"potionStock"`
	ShiniesSeen   int     `json:"shiniesSeen"`
	ShiniesCaught int     `json:"shiniesCaught"`
	PassCanClaim  bool    `json:"passCanClaim"`
	BridgeOpen    bool    `json:"bridgeOpen"`
	LastReason    string  `json:"lastReason,omitempty"`
	BlockDetail   string  `json:"blockDetail,omitempty"`
}

// StatusResponse is the compact summary returned by GET /api/status.
type StatusResponse struct {
	ServerTimeMs         int64           `json:"serverTimeMs"`
	Online               int             `json:"online"`
	Total                int             `json:"total"`
	HasAlert             bool            `json:"hasAlert"`
	PassesReady          int             `json:"passesReady"`
	SessionShiniesSeen   int             `json:"sessionShiniesSeen"`
	SessionShiniesCaught int             `json:"sessionShiniesCaught"`
	TotalGold            int64           `json:"totalGold"`
	TotalOrbs            int64           `json:"totalOrbs"`
	TotalGoldPerHour     float64         `json:"totalGoldPerHour"`
	TotalXPPerHour       float64         `json:"totalXpPerHour"`
	TotalKillsPerHour    float64         `json:"totalKillsPerHour"`
	OpenDecks            int             `json:"openDecks"`
	DesktopAvailable     bool            `json:"desktopAvailable"`
	Accounts             []StatusAccount `json:"accounts"`
}

// Server exposes the pure-Go AccountManager over HTTP + WebSocket + SSE.
type Server struct {
	addr      string
	token     string
	localOnly bool
	mgr       *pokeidle.AccountManager
	desktop   DesktopActions
	frontend  fs.FS
	httpSrv   *http.Server
}

func New(addr, token string, mgr *pokeidle.AccountManager, frontend fs.FS, opts ...Option) *Server {
	s := &Server{
		addr:     strings.TrimSpace(addr),
		token:    strings.TrimSpace(token),
		mgr:      mgr,
		frontend: frontend,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *Server) Addr() string {
	return s.addr
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Telemetry & events
	mux.HandleFunc("GET /api/status", s.guard(s.handleStatus))
	mux.HandleFunc("GET /api/telemetry", s.guard(s.handleTelemetry))
	mux.HandleFunc("/ws/telemetry", s.guard(s.handleTelemetryWS))
	mux.HandleFunc("GET /api/events", s.guard(s.handleEventsSSE))

	// Accounts & settings
	mux.HandleFunc("/api/accounts", s.guard(s.handleAccounts))
	mux.HandleFunc("POST /api/accounts/{id}/restart", s.guard(s.handleAccountRestart))
	mux.HandleFunc("POST /api/accounts/{id}/hunt", s.guard(s.handleAccountHunt))
	mux.HandleFunc("DELETE /api/accounts/{id}/hunt/pending", s.guard(s.handleAccountCancelPendingHunt))
	mux.HandleFunc("POST /api/accounts/{id}/claim-pass", s.guard(s.handleAccountClaimPass))
	mux.HandleFunc("POST /api/accounts/{id}/sell-depot", s.guard(s.handleAccountSellDepot))
	mux.HandleFunc("POST /api/pass/claim-all", s.guard(s.handleClaimAllPasses))
	mux.HandleFunc("/api/settings", s.guard(s.handleSettings))

	// Desktop integration controls
	mux.HandleFunc("POST /api/window/show", s.guard(s.handleWindowAction("show")))
	mux.HandleFunc("POST /api/window/hide", s.guard(s.handleWindowAction("hide")))
	mux.HandleFunc("POST /api/window/toggle", s.guard(s.handleWindowAction("toggle")))
	mux.HandleFunc("POST /api/deck/open", s.guard(s.handleDeckAction("open")))
	mux.HandleFunc("POST /api/deck/close", s.guard(s.handleDeckAction("close")))
	mux.HandleFunc("POST /api/theme/reload", s.guard(s.handleThemeReload))

	if s.frontend != nil {
		mux.Handle("/", http.FileServer(http.FS(s.frontend)))
	}
	return mux
}

func (s *Server) Start() error {
	if s.localOnly && !IsLoopbackAddr(s.addr) {
		return fmt.Errorf("endereço da API local deve ser loopback (127.0.0.1 / localhost), recebido: %q", s.addr)
	}

	s.httpSrv = &http.Server{
		Addr:              s.addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("[api-server] escutando em http://%s", s.addr)
	err := s.httpSrv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Reject browser-originated cross-origin mutating requests (local CSRF protection).
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if strings.TrimSpace(r.Header.Get("Origin")) != "" {
				http.Error(w, "forbidden cross-origin request", http.StatusForbidden)
				return
			}
		}

		if s.token != "" {
			auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			qtok := r.URL.Query().Get("token")
			if auth != s.token && qtok != s.token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func BuildStatusResponse(snap pokeidle.TelemetrySnapshot, desktopAvailable bool) StatusResponse {
	res := StatusResponse{
		ServerTimeMs:     snap.ServerTimeMs,
		Total:            len(snap.Accounts),
		DesktopAvailable: desktopAvailable,
		Accounts:         make([]StatusAccount, 0, len(snap.Accounts)),
	}
	for _, a := range snap.Accounts {
		if a.State == pokeidle.StateOnline {
			res.Online++
		} else if a.Enabled && (a.State == pokeidle.StateBlocked || a.State == pokeidle.StateDisconnected || a.State == pokeidle.StatePausedCooldown) {
			res.HasAlert = true
		}
		if a.State == pokeidle.StateOnline && a.Pass.CanClaim {
			res.PassesReady++
		}
		if a.BridgeAttached {
			res.OpenDecks++
		}
		res.SessionShiniesSeen += a.Session.ShiniesSeen
		res.SessionShiniesCaught += a.Session.ShiniesCaught
		res.TotalGold += a.Gold
		res.TotalOrbs += a.Orbs
		res.TotalGoldPerHour += a.Hunt.GoldPerHour
		res.TotalXPPerHour += a.Hunt.XPPerHour
		res.TotalKillsPerHour += a.Hunt.KillsPerHour

		sa := StatusAccount{
			ID:            a.ID,
			Nick:          a.Nick,
			State:         string(a.State),
			Enabled:       a.Enabled,
			Level:         a.Level,
			Gold:          a.Gold,
			Orbs:          a.Orbs,
			HuntSlug:      a.Hunt.Slug,
			HuntName:      a.Hunt.Name,
			KillsPerHour:  a.Hunt.KillsPerHour,
			XPPerHour:     a.Hunt.XPPerHour,
			GoldPerHour:   a.Hunt.GoldPerHour,
			ShiniesSeen:   a.Session.ShiniesSeen,
			ShiniesCaught: a.Session.ShiniesCaught,
			PassCanClaim:  a.State == pokeidle.StateOnline && a.Pass.CanClaim,
			BridgeOpen:    a.BridgeAttached,
			LastReason:    a.LastReason,
		}
		if a.ActivePokemon != nil {
			sa.PokemonName = a.ActivePokemon.Name
			if sa.PokemonName == "" {
				sa.PokemonName = a.ActivePokemon.Species
			}
			sa.PokemonLevel = a.ActivePokemon.Level
			sa.PokemonHP = a.ActivePokemon.HP
			sa.PokemonMaxHP = a.ActivePokemon.MaxHP
			sa.PokemonShiny = a.ActivePokemon.Shiny
		}
		if a.EquippedBall != nil {
			sa.BallName = a.EquippedBall.Name
			sa.BallStock = a.EquippedBall.Stock
		}
		if a.EquippedPotion != nil {
			sa.PotionName = a.EquippedPotion.Name
			sa.PotionStock = a.EquippedPotion.Stock
		}
		if a.Block != nil {
			sa.BlockDetail = a.Block.Detail
		}
		res.Accounts = append(res.Accounts, sa)
	}
	return res
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(BuildStatusResponse(s.mgr.Snapshot(), s.desktop != nil))
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.mgr.Snapshot())
}

func (s *Server) handleTelemetryWS(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.Close(websocket.StatusNormalClosure, "bye")

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		b, err := json.Marshal(s.mgr.Snapshot())
		if err != nil {
			return
		}
		if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.mgr.Notifier().Subscribe()
	defer unsub()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			flusher.Flush()
		}
	}
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		accs, err := s.mgr.ListAccountsRedacted()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(accs)
	case http.MethodPost:
		var req struct {
			Account  config.AccountRecord `json:"account"`
			SkipTest bool                 `json:"skipTest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		saved, probe, err := s.mgr.AddAccount(req.Account, req.SkipTest)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "probe": probe})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"account": saved, "probe": probe})
	case http.MethodDelete:
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		if err := s.mgr.DeleteAccount(id); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func parseAccountID(r *http.Request) (int, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("id de conta inválido")
	}
	return id, nil
}

func writeJSONError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
}

func (s *Server) handleAccountRestart(w http.ResponseWriter, r *http.Request) {
	id, err := parseAccountID(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.mgr.RestartAccount(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "accountId": id})
}

func (s *Server) handleAccountHunt(w http.ResponseWriter, r *http.Request) {
	id, err := parseAccountID(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Slug) == "" {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("slug da hunt é obrigatório"))
		return
	}
	conn := s.mgr.GetConnection(id)
	if conn == nil {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("conta não encontrada"))
		return
	}
	if err := conn.SelectHunt(r.Context(), strings.TrimSpace(body.Slug)); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "accountId": id, "slug": strings.TrimSpace(body.Slug)})
}

func (s *Server) handleAccountCancelPendingHunt(w http.ResponseWriter, r *http.Request) {
	id, err := parseAccountID(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	conn := s.mgr.GetConnection(id)
	if conn == nil {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("conta não encontrada"))
		return
	}
	conn.CancelPendingHunt()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "accountId": id})
}

func (s *Server) handleAccountClaimPass(w http.ResponseWriter, r *http.Request) {
	id, err := parseAccountID(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	conn := s.mgr.GetConnection(id)
	if conn == nil {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("conta não encontrada"))
		return
	}
	if err := conn.ClaimPass(r.Context()); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "accountId": id})
}

func (s *Server) handleAccountSellDepot(w http.ResponseWriter, r *http.Request) {
	id, err := parseAccountID(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	conn := s.mgr.GetConnection(id)
	if conn == nil {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("conta não encontrada"))
		return
	}
	res, err := conn.SellDepot(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "accountId": id, "result": res})
}

func (s *Server) handleClaimAllPasses(w http.ResponseWriter, r *http.Request) {
	snap := s.mgr.Snapshot()
	claimed := 0
	for _, a := range snap.Accounts {
		if a.State == pokeidle.StateOnline && a.Pass.CanClaim {
			if conn := s.mgr.GetConnection(a.ID); conn != nil {
				if err := conn.ClaimPass(r.Context()); err == nil {
					claimed++
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "claimed": claimed})
}

func (s *Server) handleWindowAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.desktop == nil {
			writeJSONError(w, http.StatusNotImplemented, fmt.Errorf("controle de janela indisponível em modo headless"))
			return
		}
		switch action {
		case "show":
			s.desktop.ShowWindow()
		case "hide":
			s.desktop.HideWindow()
		case "toggle":
			s.desktop.ToggleWindow()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "action": action})
	}
}

func (s *Server) handleDeckAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.desktop == nil {
			writeJSONError(w, http.StatusNotImplemented, fmt.Errorf("controle de deck indisponível em modo headless"))
			return
		}
		switch action {
		case "open":
			if err := s.desktop.OpenAllDeck(); err != nil {
				writeJSONError(w, http.StatusBadRequest, err)
				return
			}
		case "close":
			s.desktop.CloseAllDeck()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "action": action})
	}
}

func (s *Server) handleThemeReload(w http.ResponseWriter, r *http.Request) {
	if s.desktop == nil {
		writeJSONError(w, http.StatusNotImplemented, fmt.Errorf("tema desktop indisponível em modo headless"))
		return
	}
	available, err := s.desktop.ReloadExternalTheme()
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "available": available})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(s.mgr.Settings())
	case http.MethodPut:
		var gs config.GlobalSettings
		if err := json.NewDecoder(r.Body).Decode(&gs); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.mgr.UpdateSettings(gs); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(gs)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
