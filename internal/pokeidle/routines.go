package pokeidle

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"poke-mngr/internal/config"
)

// RoutineStatusSnapshot summarizes live routine activity for AccountTelemetry.
type RoutineStatusSnapshot struct {
	PreyDay         string `json:"preyDay,omitempty"`
	PreySpecies     string `json:"preySpecies,omitempty"`
	SacrificePts    int    `json:"sacrificePts"`
	SacrificeBuffMs int64  `json:"sacrificeBuffMs,omitempty"`
	BossAutoActive  bool   `json:"bossAutoActive"`
	BossAutoKey     string `json:"bossAutoKey,omitempty"`
	RaidWeek        string `json:"raidWeek,omitempty"`
	RaidStatus      string `json:"raidStatus,omitempty"`
	HatchingCount   int    `json:"hatchingCount"`
	HatchingMax     int    `json:"hatchingMax"`
	AutoHuntMode    string `json:"autoHuntMode,omitempty"` // "xp" | "economy" | "outland" | "pokedex" | "topcatch" | "paused" | ""
	AutoHuntNote    string `json:"autoHuntNote,omitempty"`
}

var (
	sacrificePointsTable = []int{
		10, 12, 14, 17, 20, 25, 30, 35, 42, 50, 60, 70, 80, 90, 100, 110, 125, 140,
		155, 170, 190, 210, 235, 260, 290, 320, 360, 400, 450, 500, 560, 620, 700, 780, 870, 1000,
	}
	protectedRarities = map[string]bool{
		"LEGENDARY": true,
		"MYTHIC":    true,
		"EPIC":      true,
		"":          false,
	}
	mysteryEggPriority = []int{70093, 70092, 70091} // Mystery Egg P4, P3, P2
)

// SacrificePointsForGrade mirrors the game's altar points curve (nota 3.5 .. 7.0+).
func SacrificePointsForGrade(grade float64) int {
	if math.IsNaN(grade) || math.IsInf(grade, 0) {
		return 0
	}
	d := int(math.Floor(math.Round(grade*1000)/100)) - 35
	if d < 0 {
		return 0
	}
	if d >= len(sacrificePointsTable) {
		d = len(sacrificePointsTable) - 1
	}
	return sacrificePointsTable[d]
}

// IsSafeToSacrifice checks every safety invariant before sending a Pokémon to the altar.
func IsSafeToSacrifice(
	pk map[string]any,
	activeID int,
	nick string,
	locked map[int]bool,
	creatures *CreatureCatalog,
	maxGrade float64,
) bool {
	if pk == nil || creatures == nil || !creatures.Loaded() {
		return false
	}
	id := asInt(pk["id"])
	if id <= 0 || id == activeID || locked[id] {
		return false
	}
	if pk["slot"] != nil {
		return false
	}
	if !isCaughtByMe(pk, nick) {
		return false
	}
	if asBool(pk["starter"]) || asBool(pk["shiny"]) || asBool(pk["legendary"]) || asBool(pk["lendario"]) || asBool(pk["mega"]) {
		return false
	}
	speciesID := asInt(pk["speciesId"])
	if speciesID <= 0 || speciesID >= 9000 {
		return false
	}
	if asInt(pk["heldItemId"]) > 0 || asString(pk["skin"]) != "" || pk["casa"] != nil {
		return false
	}
	if pk["tmElemental"] != nil && asString(pk["tmElemental"]) != "" {
		return false
	}
	if asBool(pk["tmAoe"]) || asBool(pk["aoe"]) || asInt(pk["refinoTotal"]) > 0 {
		return false
	}
	if asInt(pk["potencia"]) >= 4 || asInt(pk["level"]) >= 80 {
		return false
	}
	cm, ok := creatures.Get(speciesID)
	if !ok || protectedRarities[strings.ToUpper(cm.Rarity)] {
		return false
	}
	grade := asFloat(pk["nota"])
	if SacrificePointsForGrade(grade) <= 0 {
		return false
	}
	if maxGrade <= 0 {
		maxGrade = 5.0
	}
	return grade < maxGrade
}

func isCaughtByMe(pk map[string]any, nick string) bool {
	v := pk["caughtBy"]
	if b, ok := v.(bool); ok {
		return b
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(nick))
	}
	return false
}

// WeeklyRaidWindow returns the BRT raid week key (Tuesday 12:00 BRT -> Monday 16:00 BRT) and whether registration is open.
func WeeklyRaidWindow(now time.Time) (weekKey string, open bool) {
	loc := time.FixedZone("BRT", -3*3600)
	t := now.In(loc)
	wd := int(t.Weekday()) // 0=Sun..6=Sat; Tue=2
	daysSinceTue := (wd - 2 + 7) % 7
	start := time.Date(t.Year(), t.Month(), t.Day()-daysSinceTue, 12, 0, 0, 0, loc)
	if start.After(t) {
		start = start.AddDate(0, 0, -7)
	}
	end := start.AddDate(0, 0, 6)
	end = time.Date(end.Year(), end.Month(), end.Day(), 16, 0, 0, 0, loc)
	return start.Format("2006-01-02"), !t.Before(start) && !t.After(end)
}

// PreyDayKey returns the game's prey day key (rolls at 18:00 BRT = 21:00 UTC => UTC date of now+3h).
func PreyDayKey(now time.Time) string {
	return now.UTC().Add(3 * time.Hour).Format("2006-01-02")
}

// ArenaPower computes the arena power score used for PvP, Campeonato and Showdown (capLevel=150 for Showdown, 0 for compressed).
func ArenaPower(pk map[string]any, capLevel int) float64 {
	n := asFloat(pk["level"])
	if n < 1 {
		n = 1
	}
	var la float64
	if capLevel > 0 {
		la = math.Min(n, float64(capLevel))
	} else if n <= 150 {
		la = n
	} else {
		la = math.Max(150, math.Round(150*math.Pow(n/150, 0.45)))
	}
	st := asMap(pk["stats"])
	f := la / n
	atk := math.Max(asFloat(st["atk"]), asFloat(st["spAtk"])) * f
	dfn := ((asFloat(st["def"]) + asFloat(st["spDef"])) / 2.0) * f
	hp := math.Max(24, asFloat(st["hp"])*f*12.0)
	return ((2.0*la)/5.0 + 2.0) * atk * hp * dfn
}

type RoutineManager struct {
	mu          sync.Mutex
	accName     string
	nick        string
	sendFn      func(context.Context, any) error
	creatures   *CreatureCatalog
	catalog     *ItemCatalog
	manualPause *ManualPauseTracker

	connectedAt    time.Time
	lastPassAt     time.Time
	lastPreyAt     time.Time
	preyRolledDay  string
	preyChosenDay  string
	preyChosenName string
	preyCardDay    string
	preyCard       map[string]any

	lastHatchAt      time.Time
	lastSacrificeAt  time.Time
	lastTournamentAt time.Time
	lastBossAt       time.Time
	lastRaidAt       time.Time
	raidWeeks        map[string]string // weekKey -> "tentado" | "inscrito"

	lastAutoDepotAt  time.Time
	lastAutoColAt    time.Time
	lastAutoBallAt   time.Time
	lastAutoPotionAt time.Time
	lastNativeAutoAt time.Time
	lastHealAt       time.Time

	triedCamp    map[string]bool
	triedSd      map[string]bool
	campTeamKey  string
	sdTeamKey    string

	bossCatalog []map[string]any
	ballCatalog []map[string]any
}

func NewRoutineManager(
	accName, nick string,
	sendFn func(context.Context, any) error,
	creatures *CreatureCatalog,
	catalog *ItemCatalog,
	manualPause *ManualPauseTracker,
) *RoutineManager {
	return &RoutineManager{
		accName:     accName,
		nick:        nick,
		sendFn:      sendFn,
		creatures:   creatures,
		catalog:     catalog,
		manualPause: manualPause,
		raidWeeks:   map[string]string{},
		triedCamp:   map[string]bool{},
		triedSd:     map[string]bool{},
	}
}

func (rm *RoutineManager) OnWelcome(welcome map[string]any) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.connectedAt = time.Now()
	rm.lastPassAt = time.Time{}

	rm.bossCatalog = nil
	for _, raw := range asSlice(welcome["bossesCatalogo"]) {
		if m := asMap(raw); m != nil {
			rm.bossCatalog = append(rm.bossCatalog, deepCloneMap(m))
		}
	}
	if len(rm.bossCatalog) == 0 {
		for _, raw := range asSlice(welcome["bosses"]) {
			if m := asMap(raw); m != nil {
				rm.bossCatalog = append(rm.bossCatalog, deepCloneMap(m))
			}
		}
	}

	rm.ballCatalog = nil
	for _, raw := range asSlice(welcome["catalogoBolas"]) {
		if m := asMap(raw); m != nil {
			rm.ballCatalog = append(rm.ballCatalog, deepCloneMap(m))
		}
	}
}

func (rm *RoutineManager) HandleFrame(ctx context.Context, msg map[string]any, estado map[string]any, opts config.AccountOptions) {
	t := asString(msg["t"])
	switch t {
	case "prey":
		rm.handlePreyFrame(msg)
	case "raid":
		rm.handleRaidFrame(msg)
	case "campeonato":
		if opts.Automation.AutoTournaments {
			rm.handleCampeonatoFrame(ctx, msg, estado)
		}
	case "showdown":
		if opts.Automation.AutoTournaments {
			rm.handleShowdownFrame(ctx, msg, estado)
		}
	}
}

func (rm *RoutineManager) handlePreyFrame(msg map[string]any) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	dia := asString(msg["dia"])
	if dia == "" {
		dia = PreyDayKey(time.Now())
	}
	if c := asMap(msg["cartela"]); c != nil {
		rm.preyCardDay = dia
		rm.preyCard = deepCloneMap(c)
	} else if cs := asSlice(msg["cartelas"]); len(cs) > 0 {
		if c0 := asMap(cs[0]); c0 != nil {
			rm.preyCardDay = dia
			rm.preyCard = deepCloneMap(c0)
		}
	}
}

func (rm *RoutineManager) handleRaidFrame(msg map[string]any) {
	if rec := asString(msg["recusa"]); rec != "" {
		log.Printf("[%s] raid: recusado — %s", rm.accName, rec)
		return
	}
	if asString(msg["acao"]) == "inscreveu" || asBool(msg["inscrito"]) {
		wk, _ := WeeklyRaidWindow(time.Now())
		rm.mu.Lock()
		rm.raidWeeks[wk] = "inscrito"
		rm.mu.Unlock()
		log.Printf("[%s] raid semanal: inscrito na semana %s", rm.accName, wk)
	}
}

func (rm *RoutineManager) handleCampeonatoFrame(ctx context.Context, msg map[string]any, estado map[string]any) {
	if rec := asString(msg["recusa"]); rec != "" {
		log.Printf("[%s] campeonato: recusado — %s", rm.accName, rec)
		return
	}
	if msg["andou"] != nil || msg["fita"] != nil {
		return
	}
	if asString(msg["acao"]) == "inscreveu" {
		log.Printf("[%s] campeonato: inscrito! solicitando detalhes para montar equipe", rm.accName)
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				_ = rm.sendFn(ctx, map[string]any{"t": "campeonato.info", "id": nil})
			}
		}()
		return
	}
	if asString(msg["acao"]) != "" {
		return
	}

	c := asMap(msg["campeonato"])
	if c == nil {
		return
	}
	cid := idString(c["id"])
	if cid == "" {
		return
	}
	eu := asMap(msg["eu"])
	enrolled := asBool(eu["inscrito"]) || eu["seed"] != nil
	lv := asInt(estado["level"])
	nowMs := time.Now().UnixMilli()
	fromMs := asInt64(c["inscricoesDe"])
	toMs := asInt64(c["inscricoesAte"])
	windowOK := (fromMs == 0 || nowMs >= fromMs) && (toMs == 0 || nowMs <= toMs)
	minLv := asInt(c["nivelMin"])
	maxLv := asInt(c["nivelMax"])
	levelOK := lv >= minLv && (maxLv == 0 || lv <= maxLv)

	pks := asSlice(estado["pokemons"])
	if enrolled && (c["equipeAberta"] == nil || asBool(c["equipeAberta"])) {
		teamIDs := asIntSlice(asMap(eu["equipe"])["ids"])
		if tournamentTeamNeedsFix(teamIDs, pks) {
			key := cid + ":" + aoeSignature(pks)
			rm.mu.Lock()
			already := rm.campTeamKey == key
			if !already {
				rm.campTeamKey = key
			}
			rm.mu.Unlock()
			if !already {
				restr := asMap(c["restricoes"])
				chosen := pickTournamentTeam(pks, 0, restr, false)
				if len(chosen) > 0 {
					log.Printf("[%s] campeonato: montando equipe (%d pokémons) para %s", rm.accName, len(chosen), cid)
					_ = rm.sendFn(ctx, map[string]any{"t": "campeonato.equipe", "id": c["id"], "pokemonIds": chosen})
				}
			}
		}
	}

	if enrolled || asBool(c["temSenha"]) || !windowOK || !levelOK {
		return
	}
	rm.mu.Lock()
	if rm.triedCamp[cid] {
		rm.mu.Unlock()
		return
	}
	rm.triedCamp[cid] = true
	rm.mu.Unlock()

	log.Printf("[%s] campeonato: inscrevendo em %s", rm.accName, cid)
	_ = rm.sendFn(ctx, map[string]any{"t": "campeonato.inscrever", "id": c["id"]})
}

func (rm *RoutineManager) handleShowdownFrame(ctx context.Context, msg map[string]any, estado map[string]any) {
	if rec := asString(msg["recusa"]); rec != "" {
		log.Printf("[%s] showdown: recusado — %s", rm.accName, rec)
		return
	}
	if asString(msg["acao"]) != "" {
		if asString(msg["acao"]) == "inscreveu" {
			log.Printf("[%s] showdown: inscrito!", rm.accName)
		}
		return
	}

	pks := asSlice(estado["pokemons"])
	if c := asMap(msg["campeonato"]); c != nil && asString(c["tipo"]) == "showdown" {
		cid := idString(c["id"])
		eu := asMap(msg["eu"])
		if cid != "" && asBool(eu["inscrito"]) && asBool(c["equipeAberta"]) {
			teamIDs := asIntSlice(asMap(eu["equipe"])["ids"])
			if tournamentTeamNeedsFix(teamIDs, pks) {
				key := cid + ":" + aoeSignature(pks)
				rm.mu.Lock()
				already := rm.sdTeamKey == key
				if !already {
					rm.sdTeamKey = key
				}
				rm.mu.Unlock()
				if !already {
					chosen := pickTournamentTeam(pks, 150, nil, true)
					if len(chosen) > 0 {
						log.Printf("[%s] showdown: montando equipe (%d pokémons) para %s", rm.accName, len(chosen), cid)
						_ = rm.sendFn(ctx, map[string]any{"t": "showdown.equipe", "id": c["id"], "pokemonIds": chosen})
					}
				}
			}
		}
	}

	lv := asInt(estado["level"])
	nowMs := time.Now().UnixMilli()
	for _, raw := range asSlice(msg["lista"]) {
		ev := asMap(raw)
		if ev == nil || asString(ev["tipo"]) != "showdown" {
			continue
		}
		eid := idString(ev["id"])
		if eid == "" {
			continue
		}
		fromMs := asInt64(ev["inscricoesDe"])
		toMs := asInt64(ev["inscricoesAte"])
		windowOK := fromMs <= nowMs && nowMs <= toMs
		minLv := asInt(ev["nivelMin"])
		if minLv <= 0 {
			minLv = 100
		}
		eu := asMap(ev["eu"])
		enrolled := asBool(ev["inscrito"]) || asBool(eu["inscrito"]) || eu["seed"] != nil
		if enrolled || !windowOK || lv < minLv {
			continue
		}
		rm.mu.Lock()
		if rm.triedSd[eid] {
			rm.mu.Unlock()
			continue
		}
		rm.triedSd[eid] = true
		rm.mu.Unlock()

		log.Printf("[%s] showdown: inscrevendo em %s", rm.accName, eid)
		_ = rm.sendFn(ctx, map[string]any{"t": "showdown.inscrever", "id": ev["id"]})
	}
}

func aoeSignature(pks []any) string {
	var ids []int
	for _, raw := range pks {
		p := asMap(raw)
		if p != nil && (asBool(p["tmAoe"]) || asBool(p["aoe"])) {
			ids = append(ids, asInt(p["id"]))
		}
	}
	sort.Ints(ids)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

func tournamentTeamNeedsFix(teamIDs []int, pks []any) bool {
	if len(teamIDs) == 0 {
		return true
	}
	byID := make(map[int]map[string]any, len(pks))
	for _, raw := range pks {
		if p := asMap(raw); p != nil {
			byID[asInt(p["id"])] = p
		}
	}
	for _, id := range teamIDs {
		p := byID[id]
		if p == nil || asBool(p["tmAoe"]) || asBool(p["aoe"]) {
			return true
		}
	}
	return false
}

func pickTournamentTeam(pks []any, capLevel int, restr map[string]any, showdown bool) []int {
	type cand struct {
		id    int
		power float64
	}
	var cands []cand
	for _, raw := range pks {
		p := asMap(raw)
		if p == nil {
			continue
		}
		id := asInt(p["id"])
		if id <= 0 || asBool(p["tmAoe"]) || asBool(p["aoe"]) {
			continue
		}
		if showdown {
			if asBool(p["shiny"]) || asInt(p["potencia"]) >= 5 || asBool(p["legendary"]) || asBool(p["lendario"]) || asInt(p["speciesId"]) >= 2000 {
				continue
			}
		} else if restr != nil {
			if asBool(restr["semShiny"]) && asBool(p["shiny"]) {
				continue
			}
			if asBool(restr["semP5"]) && asInt(p["potencia"]) >= 5 {
				continue
			}
			if asBool(restr["semLendario"]) && (asBool(p["legendary"]) || asBool(p["lendario"])) {
				continue
			}
		}
		cands = append(cands, cand{id: id, power: ArenaPower(p, capLevel)})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].power > cands[j].power })
	if len(cands) > 5 {
		cands = cands[:5]
	}
	out := make([]int, len(cands))
	for i, c := range cands {
		out[i] = c.id
	}
	return out
}

// Tick runs periodic free/endgame routines and native automation safeguards using a cloned state snapshot.
func (rm *RoutineManager) Tick(ctx context.Context, opts config.AccountOptions, estado map[string]any, hunts []any, activePk map[string]any) {
	if estado == nil {
		return
	}
	cfg := opts.Automation
	cfg.Normalize()
	now := time.Now()

	// 1. Auto-Passe (no login e a cada 6h)
	if cfg.AutoPass {
		rm.tickPass(ctx, now, estado)
	}

	// 2. Auto-Heal Center (se time inteiro caiu)
	if cfg.AutoHealCenter {
		rm.tickHealCenter(ctx, now, estado)
	}

	// 3. Automações nativas (auto.set, Auto Venda Depot, Auto Coleção)
	if cfg.EnsureNativeAutos || cfg.AutoDepotSell || cfg.AutoCollectionGrade || cfg.SmartCatchTriage {
		rm.tickNativeAutos(ctx, now, opts, cfg, estado, activePk)
	}

	// 4. Auto-Prey (cartela grátis diária após 18h BRT)
	if cfg.AutoPrey {
		rm.tickPrey(ctx, now, estado, hunts)
	}

	// 5. Auto-Chocadeira (Mystery Eggs P4/P3/P2)
	if cfg.AutoHatchery {
		rm.tickHatchery(ctx, now, estado)
	}

	// 6. Auto-Sacrifício (capturas seguras de nota 3.5..max -> +20% XP)
	if cfg.AutoSacrifice {
		rm.tickSacrifice(ctx, now, cfg, estado)
	}

	// 7. Auto-Torneios (Campeonato + Showdown a cada 6h)
	if cfg.AutoTournaments {
		rm.tickTournaments(ctx, now)
	}

	// 8. Auto-Raid Semanal (terça 12h -> segunda 16h BRT)
	if cfg.AutoRaid {
		rm.tickRaid(ctx, now, estado)
	}

	// 9. Auto-Bosses (Nv >= BossMinLevel, preservando reserva para Raid)
	if cfg.AutoBosses {
		rm.tickBosses(ctx, now, cfg, estado)
	}
}

func (rm *RoutineManager) tickPass(ctx context.Context, now time.Time, estado map[string]any) {
	rm.mu.Lock()
	due := rm.lastPassAt.IsZero() || now.Sub(rm.lastPassAt) >= 6*time.Hour
	if !due {
		if p := asMap(estado["passe"]); p != nil && asBool(p["podeResgatar"]) && now.Sub(rm.lastPassAt) >= 2*time.Minute {
			due = true
		}
	}
	if !due {
		rm.mu.Unlock()
		return
	}
	rm.lastPassAt = now
	rm.mu.Unlock()

	log.Printf("[%s] rotina: resgatando passe diário", rm.accName)
	_ = rm.sendFn(ctx, map[string]any{"t": "passe.resgatar"})
}

func (rm *RoutineManager) tickHealCenter(ctx context.Context, now time.Time, estado map[string]any) {
	rm.mu.Lock()
	if now.Sub(rm.lastHealAt) < 15*time.Second {
		rm.mu.Unlock()
		return
	}
	rm.mu.Unlock()

	var teamAlive, teamCount int
	for _, raw := range asSlice(estado["pokemons"]) {
		p := asMap(raw)
		if p == nil || p["slot"] == nil {
			continue
		}
		teamCount++
		if asInt(p["hp"]) > 0 {
			teamAlive++
		}
	}
	if teamCount > 0 && teamAlive == 0 {
		rm.mu.Lock()
		rm.lastHealAt = now
		rm.mu.Unlock()
		log.Printf("[%s] rotina: time inteiro desmaiado → curando no Centro", rm.accName)
		_ = rm.sendFn(ctx, map[string]any{"t": "centro.curar"})
	}
}

func buildAutoSetBase(auto map[string]any, patch map[string]any) map[string]any {
	out := map[string]any{"t": "auto.set"}
	keys := []string{
		"autoBallAteCapturar", "autoBallSemParar", "autoBall", "ballIds",
		"autoRevive", "reviveIds", "autoPotion", "potionIds", "hpLimiar",
		"autoVoltarHunt", "pvpAutoFila",
	}
	for _, k := range keys {
		if v, exists := auto[k]; exists {
			out[k] = v
		}
	}
	for k, v := range patch {
		out[k] = v
	}
	return out
}

func (rm *RoutineManager) tickNativeAutos(
	ctx context.Context,
	now time.Time,
	opts config.AccountOptions,
	cfg config.AutomationConfig,
	estado map[string]any,
	activePk map[string]any,
) {
	if rm.manualPause != nil && rm.manualPause.IsAutoPaused() {
		return
	}
	auto := asMap(estado["automation"])
	if auto == nil {
		return
	}

	// Auto Venda do Depot: quando Triagem Inteligente está ligada, desliga Auto Venda nativa
	// para que as capturas caiam no Depot e sejam avaliadas pela projeção PvP antes de vender.
	if cfg.SmartCatchTriage && asBool(auto["autoVendaDepot"]) {
		rm.mu.Lock()
		ok := now.Sub(rm.lastAutoDepotAt) >= time.Minute
		if ok {
			rm.lastAutoDepotAt = now
		}
		rm.mu.Unlock()
		if ok {
			log.Printf("[%s] triagem PvP: desligando Auto Venda nativa do Depot para avaliar capturas", rm.accName)
			_ = rm.sendFn(ctx, map[string]any{"t": "shop.autoVendaDepot", "ativo": false})
			return
		}
	}
	if cfg.AutoDepotSell && !cfg.SmartCatchTriage && !asBool(auto["autoVendaDepot"]) {
		rm.mu.Lock()
		ok := now.Sub(rm.lastAutoDepotAt) >= 2*time.Minute
		if ok {
			rm.lastAutoDepotAt = now
		}
		rm.mu.Unlock()
		if ok {
			log.Printf("[%s] rotina: ligando Auto Venda do Depot", rm.accName)
			_ = rm.sendFn(ctx, map[string]any{"t": "shop.autoVendaDepot", "ativo": true})
			return
		}
	}

	// Auto Coleção por nota
	if cfg.AutoCollectionGrade || cfg.SmartCatchTriage {
		minGrade := cfg.CollectionMinGrade
		if cfg.SmartCatchTriage && minGrade > 3.5 {
			minGrade = 3.5
		}
		curCol := asMap(auto["autoColecao"])
		notaObj := asMap(curCol["nota"])
		needUpdate := !asBool(notaObj["on"]) || math.Abs(asFloat(notaObj["min"])-minGrade) > 0.01
		if needUpdate {
			rm.mu.Lock()
			ok := now.Sub(rm.lastAutoColAt) >= 5*time.Minute
			if ok {
				rm.lastAutoColAt = now
			}
			rm.mu.Unlock()
			if ok {
				regra := deepCloneMap(curCol)
				if regra == nil {
					regra = map[string]any{}
				}
				regra["nota"] = map[string]any{"on": true, "min": minGrade}
				regra["shiny"] = map[string]any{"on": true}
				regra["lendario"] = map[string]any{"on": true}
				regra["potencial"] = map[string]any{"on": true}
				log.Printf("[%s] rotina: configurando Auto Coleção (nota >= %.1f)", rm.accName, minGrade)
				_ = rm.sendFn(ctx, map[string]any{"t": "shop.autoColecao", "regra": regra})
				return
			}
		}
	}

	if !cfg.EnsureNativeAutos {
		return
	}

	// VIP autoBallSemParar (se conta for VIP e autoCatch habilitado)
	loja := asMap(estado["loja"])
	isVIP := asBool(loja["vip"])
	if isVIP && opts.AutoCatch {
		rm.mu.Lock()
		balls := append([]map[string]any(nil), rm.ballCatalog...)
		canBall := now.Sub(rm.lastAutoBallAt) >= time.Minute
		rm.mu.Unlock()
		if canBall {
			var wantIDs []int
			if opts.BallID != nil && config.KnownBallIDs[*opts.BallID] {
				wantIDs = []int{*opts.BallID}
			} else if len(balls) > 0 {
				bagBalls := asMap(estado["balls"])
				type bCand struct {
					id   int
					rate float64
				}
				var bc []bCand
				for _, b := range balls {
					bid := asInt(b["id"])
					if mapIntValue(bagBalls, bid) <= 0 {
						continue
					}
					if cfg.KeepBeastBall && b["compravel"] != nil && !asBool(b["compravel"]) {
						continue
					}
					if cfg.KeepBeastBall && bid == 5 {
						continue
					}
					bc = append(bc, bCand{id: bid, rate: asFloat(b["catchRate"])})
				}
				sort.Slice(bc, func(i, j int) bool { return bc[i].rate > bc[j].rate })
				if len(bc) > 0 {
					wantIDs = make([]int, len(bc))
					for i, x := range bc {
						wantIDs[i] = x.id
					}
				}
			}
			if len(wantIDs) > 0 {
				curIDs := asIntSlice(auto["ballIds"])
				if !asBool(auto["autoBallSemParar"]) || asBool(auto["autoBallAteCapturar"]) || !intSlicesEqual(curIDs, wantIDs) {
					rm.mu.Lock()
					rm.lastAutoBallAt = now
					rm.mu.Unlock()
					log.Printf("[%s] rotina VIP: ligando Lançar sem Parar (bolas %v)", rm.accName, wantIDs)
					_ = rm.sendFn(ctx, buildAutoSetBase(auto, map[string]any{
						"autoBallSemParar":    true,
						"autoBallAteCapturar": false,
						"ballIds":             wantIDs,
					}))
					return
				}
			}
		}
	}

	// Poções + HP limiar
	if opts.AutoPotion {
		curLimiar := asFloat(auto["hpLimiar"])
		limiarDiff := math.Abs(curLimiar-cfg.HpThreshold) > 0.005
		if limiarDiff || !asBool(auto["autoPotion"]) {
			rm.mu.Lock()
			ok := now.Sub(rm.lastAutoPotionAt) >= time.Minute
			if ok {
				rm.lastAutoPotionAt = now
			}
			rm.mu.Unlock()
			if ok {
				var order []int
				if opts.PotionID != nil && config.KnownPotionIDs[*opts.PotionID] {
					order = []int{*opts.PotionID}
				} else {
					maxHP := asInt(activePk["maxHp"])
					if maxHP <= 0 {
						maxHP = 100
					}
					order = buildOptimalPotionOrder(maxHP)
				}
				log.Printf("[%s] rotina: configurando Auto-Poção (HP < %d%%)", rm.accName, int(math.Round(cfg.HpThreshold*100)))
				_ = rm.sendFn(ctx, buildAutoSetBase(auto, map[string]any{
					"autoPotion": true,
					"hpLimiar":   cfg.HpThreshold,
					"potionIds":  order,
				}))
				return
			}
		}
	}

	// Automações grátis (revive, poção, voltar à hunt)
	if !asBool(auto["autoRevive"]) || !asBool(auto["autoPotion"]) || !asBool(auto["autoVoltarHunt"]) {
		rm.mu.Lock()
		ok := now.Sub(rm.lastNativeAutoAt) >= 45*time.Second
		if ok {
			rm.lastNativeAutoAt = now
		}
		rm.mu.Unlock()
		if ok {
			log.Printf("[%s] rotina: religando automações grátis (revive, poção, voltar à hunt)", rm.accName)
			_ = rm.sendFn(ctx, buildAutoSetBase(auto, map[string]any{
				"autoRevive":     true,
				"autoPotion":     true,
				"autoVoltarHunt": true,
			}))
		}
	}
}

func buildOptimalPotionOrder(maxHP int) []int {
	// Maior poção que não desperdiça (cura <= maxHP) primeiro, depois maiores, depois menores, por fim Golden Potion.
	potions := []struct {
		id   int
		heal int
	}{
		{200, 60},
		{201, 150},
		{202, 400},
		{203, 1000},
		{204, 3000},
	}
	chosen := potions[0]
	for _, p := range potions {
		if p.heal <= maxHP {
			chosen = p
		}
	}
	order := []int{chosen.id}
	for _, p := range potions {
		if p.heal > chosen.heal {
			order = append(order, p.id)
		}
	}
	for i := len(potions) - 1; i >= 0; i-- {
		if potions[i].heal < chosen.heal {
			order = append(order, potions[i].id)
		}
	}
	order = append(order, 70070)
	return order
}

func (rm *RoutineManager) tickPrey(ctx context.Context, now time.Time, estado map[string]any, hunts []any) {
	rm.mu.Lock()
	if now.Sub(rm.lastPreyAt) < time.Minute {
		rm.mu.Unlock()
		return
	}
	rm.lastPreyAt = now
	day := PreyDayKey(now)
	var card map[string]any
	if rm.preyCardDay == day && rm.preyCard != nil {
		card = rm.preyCard
	}
	rolled := rm.preyRolledDay == day
	chosen := rm.preyChosenDay == day
	rm.mu.Unlock()

	if card == nil {
		preyObj := asMap(asMap(estado["automation"])["prey"])
		if preyObj != nil && asString(preyObj["dia"]) == day {
			if cs := asSlice(preyObj["cartelas"]); len(cs) > 0 {
				card = asMap(cs[0])
			}
		}
	}

	lista := asSlice(card["lista"])
	if len(lista) == 0 {
		if rolled {
			return
		}
		rm.mu.Lock()
		rm.preyRolledDay = day
		rm.mu.Unlock()
		nVal := 0
		if nSlice := asSlice(card["n"]); len(nSlice) > 0 {
			nVal = asInt(nSlice[0])
		}
		log.Printf("[%s] prey: roletando cartela grátis do dia %s", rm.accName, day)
		_ = rm.sendFn(ctx, map[string]any{
			"t":         "prey.roletar",
			"cartela":   0,
			"categoria": "tudo",
			"dia":       day,
			"n":         nVal,
		})
		return
	}

	if card["pk"] != nil || chosen {
		if card["pk"] != nil {
			pkID := asInt(card["pk"])
			if cm, ok := rm.creatures.Get(pkID); ok && cm.Name != "" {
				rm.mu.Lock()
				rm.preyChosenDay = day
				rm.preyChosenName = cm.Name
				rm.mu.Unlock()
			}
		}
		return
	}

	huntSlug := asString(estado["huntSlug"])
	var curHunt map[string]any
	for _, raw := range hunts {
		if h := asMap(raw); h != nil && asString(h["slug"]) == huntSlug {
			curHunt = h
			break
		}
	}
	curLevel := asInt(curHunt["nivel"])
	var sameLevelHunts []map[string]any
	if curHunt != nil {
		for _, raw := range hunts {
			if h := asMap(raw); h != nil && asInt(h["nivel"]) == curLevel {
				sameLevelHunts = append(sameLevelHunts, h)
			}
		}
	}

	scoreSpecies := func(pokeID int) int {
		pts := func(hs []map[string]any) int {
			total := 0
			for _, h := range hs {
				for _, er := range asSlice(h["especies"]) {
					e := asMap(er)
					if e != nil && asInt(e["pokeId"]) == pokeID {
						p := asInt(e["pontos"])
						if p <= 0 {
							p = 1
						}
						total += p
					}
				}
			}
			return total
		}
		var curList []map[string]any
		if curHunt != nil {
			curList = []map[string]any{curHunt}
		}
		return 100*pts(curList) + pts(sameLevelHunts)
	}

	bestPK := asInt(lista[0])
	bestScore := -1
	for _, item := range lista {
		id := asInt(item)
		if sc := scoreSpecies(id); sc > bestScore {
			bestScore = sc
			bestPK = id
		}
	}
	spName := fmt.Sprintf("#%d", bestPK)
	if cm, ok := rm.creatures.Get(bestPK); ok && cm.Name != "" {
		spName = cm.Name
	}

	rm.mu.Lock()
	rm.preyChosenDay = day
	rm.preyChosenName = spName
	rm.mu.Unlock()

	log.Printf("[%s] prey: escolhendo %s (score %d) na cartela grátis", rm.accName, spName, bestScore)
	_ = rm.sendFn(ctx, map[string]any{
		"t":       "prey.escolher",
		"cartela": 0,
		"dia":     day,
		"pk":      bestPK,
	})
}

func (rm *RoutineManager) tickHatchery(ctx context.Context, now time.Time, estado map[string]any) {
	rm.mu.Lock()
	if now.Sub(rm.lastHatchAt) < time.Minute {
		rm.mu.Unlock()
		return
	}
	rm.mu.Unlock()

	ch := asMap(estado["chocadeira"])
	if ch == nil {
		return
	}
	items := asMap(estado["items"])
	eggID := 0
	for _, id := range mysteryEggPriority {
		if mapIntValue(items, id) > 0 {
			eggID = id
			break
		}
	}
	if eggID == 0 {
		return
	}
	totalSlots := asInt(ch["total"])
	if totalSlots <= 0 {
		totalSlots = 1
	}
	ovos := asSlice(ch["ovos"])
	if len(ovos) >= totalSlots {
		return
	}
	used := map[int]bool{}
	for i, raw := range ovos {
		o := asMap(raw)
		if o != nil && o["slot"] != nil {
			used[asInt(o["slot"])] = true
		} else {
			used[i] = true
		}
	}
	freeSlot := -1
	for i := 0; i < totalSlots; i++ {
		if !used[i] {
			freeSlot = i
			break
		}
	}
	if freeSlot < 0 {
		return
	}

	rm.mu.Lock()
	rm.lastHatchAt = now
	rm.mu.Unlock()
	log.Printf("[%s] chocadeira: colocando ovo %d no slot %d", rm.accName, eggID, freeSlot)
	_ = rm.sendFn(ctx, map[string]any{
		"t":    "chocadeira.colocar",
		"slot": freeSlot,
		"ovo":  eggID,
	})
}

func (rm *RoutineManager) tickSacrifice(ctx context.Context, now time.Time, cfg config.AutomationConfig, estado map[string]any) {
	rm.mu.Lock()
	if now.Sub(rm.lastSacrificeAt) < 2*time.Minute {
		rm.mu.Unlock()
		return
	}
	rm.lastSacrificeAt = now
	rm.mu.Unlock()

	auto := asMap(estado["automation"])
	sac := asMap(auto["sacrificio"])
	pts := asInt(sac["pts"])
	buffUntilMs := asInt64(sac["ate"])
	nowMs := now.UnixMilli()

	// Resgatar se atingiu meta e não estoura o teto de 30 dias acumulados
	if pts >= cfg.SacrificeRedeemPts {
		baseMs := buffUntilMs
		if baseMs < nowMs {
			baseMs = nowMs
		}
		if baseMs+int64(336*time.Hour/time.Millisecond)-nowMs <= int64(30*24*time.Hour/time.Millisecond) {
			log.Printf("[%s] sacrifício: resgatando %d pontos (+20%% XP por 14 dias)", rm.accName, pts)
			_ = rm.sendFn(ctx, map[string]any{"t": "sacrificio.resgatar"})
			return
		}
	}
	if pts >= 1000 {
		return
	}

	pks := asSlice(estado["pokemons"])
	if len(pks) <= 2 {
		return
	}
	activeID := asInt(estado["activeId"])
	locked := map[int]bool{}
	for _, id := range asIntSlice(auto["pokemonTravado"]) {
		locked[id] = true
	}

	type sacCand struct {
		id    int
		grade float64
		pts   int
	}
	var cands []sacCand
	for _, raw := range pks {
		p := asMap(raw)
		if IsSafeToSacrifice(p, activeID, rm.nick, locked, rm.creatures, cfg.SacrificeMaxGrade) {
			g := asFloat(p["nota"])
			cands = append(cands, sacCand{
				id:    asInt(p["id"]),
				grade: g,
				pts:   SacrificePointsForGrade(g),
			})
		}
	}
	if len(cands) == 0 {
		return
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].grade < cands[j].grade })

	maxN := len(pks) - 2
	if maxN > 50 {
		maxN = 50
	}
	if len(cands) > maxN {
		cands = cands[:maxN]
	}
	ids := make([]int, len(cands))
	gain := 0
	for i, c := range cands {
		ids[i] = c.id
		gain += c.pts
	}
	log.Printf("[%s] sacrifício: enviando %d pokémons (+%d pts, barra %d/1000)", rm.accName, len(ids), gain, pts)
	_ = rm.sendFn(ctx, map[string]any{
		"t":          "sacrificio.sacrificar",
		"pokemonIds": ids,
	})
}

func (rm *RoutineManager) tickTournaments(ctx context.Context, now time.Time) {
	rm.mu.Lock()
	if rm.connectedAt.IsZero() || now.Sub(rm.connectedAt) < time.Minute {
		rm.mu.Unlock()
		return
	}
	if !rm.lastTournamentAt.IsZero() && now.Sub(rm.lastTournamentAt) < 6*time.Hour {
		rm.mu.Unlock()
		return
	}
	rm.lastTournamentAt = now
	rm.mu.Unlock()

	_ = rm.sendFn(ctx, map[string]any{"t": "campeonato.info", "id": nil})
	_ = rm.sendFn(ctx, map[string]any{"t": "showdown.info"})
}

func (rm *RoutineManager) tickRaid(ctx context.Context, now time.Time, estado map[string]any) {
	rm.mu.Lock()
	if !rm.lastRaidAt.IsZero() && now.Sub(rm.lastRaidAt) < time.Hour {
		rm.mu.Unlock()
		return
	}
	wk, open := WeeklyRaidWindow(now)
	if !open || rm.raidWeeks[wk] != "" {
		rm.mu.Unlock()
		return
	}
	tokens := mapIntValue(asMap(estado["items"]), 70000)
	if tokens < 1 {
		rm.mu.Unlock()
		return
	}
	rm.lastRaidAt = now
	rm.raidWeeks[wk] = "tentado"
	rm.mu.Unlock()

	log.Printf("[%s] raid semanal: inscrevendo na semana %s (1 Boss Token)", rm.accName, wk)
	_ = rm.sendFn(ctx, map[string]any{"t": "raid.info"})
	_ = rm.sendFn(ctx, map[string]any{"t": "raid.inscrever"})
}

func (rm *RoutineManager) tickBosses(ctx context.Context, now time.Time, cfg config.AutomationConfig, estado map[string]any) {
	rm.mu.Lock()
	if now.Sub(rm.lastBossAt) < time.Minute || len(rm.bossCatalog) == 0 {
		rm.mu.Unlock()
		return
	}
	catalog := append([]map[string]any(nil), rm.bossCatalog...)
	rm.mu.Unlock()

	lv := asInt(estado["level"])
	tokens := mapIntValue(asMap(estado["items"]), 70000)
	boss := asMap(estado["boss"])
	bossAuto := asBool(boss["auto"])
	bossArena := boss["arena"] != nil

	if bossAuto && tokens <= cfg.BossTokenReserve {
		rm.mu.Lock()
		rm.lastBossAt = now
		rm.mu.Unlock()
		log.Printf("[%s] bosses: parando boss.auto (restam %d tokens, reserva=%d)", rm.accName, tokens, cfg.BossTokenReserve)
		_ = rm.sendFn(ctx, map[string]any{
			"t":     "boss.auto",
			"ativo": false,
			"key":   boss["autoKey"],
		})
		return
	}

	if lv < cfg.BossMinLevel || bossAuto || bossArena || tokens <= cfg.BossTokenReserve {
		return
	}

	var best map[string]any
	bestMin := -1
	for _, b := range catalog {
		req := asInt(b["minNivelTreinador"])
		if req <= 0 {
			req = asInt(b["level"])
		}
		if req > 0 && req <= lv && req > bestMin {
			bestMin = req
			best = b
		}
	}
	if best == nil || asString(best["key"]) == "" {
		return
	}

	rm.mu.Lock()
	rm.lastBossAt = now
	rm.mu.Unlock()
	log.Printf("[%s] bosses: iniciando boss.auto em %s (Nv %d, tokens=%d, reserva=%d)", rm.accName, asString(best["name"]), bestMin, tokens, cfg.BossTokenReserve)
	_ = rm.sendFn(ctx, map[string]any{
		"t":     "boss.auto",
		"ativo": true,
		"key":   best["key"],
	})
}

func (rm *RoutineManager) Snapshot(estado map[string]any) RoutineStatusSnapshot {
	rm.mu.Lock()
	preyDay := rm.preyChosenDay
	preySp := rm.preyChosenName
	wk, _ := WeeklyRaidWindow(time.Now())
	raidSt := rm.raidWeeks[wk]
	rm.mu.Unlock()

	sac := asMap(asMap(estado["automation"])["sacrificio"])
	boss := asMap(estado["boss"])
	ch := asMap(estado["chocadeira"])
	return RoutineStatusSnapshot{
		PreyDay:         preyDay,
		PreySpecies:     preySp,
		SacrificePts:    asInt(sac["pts"]),
		SacrificeBuffMs: asInt64(sac["ate"]),
		BossAutoActive:  asBool(boss["auto"]),
		BossAutoKey:     asString(boss["autoKey"]),
		RaidWeek:        wk,
		RaidStatus:      raidSt,
		HatchingCount:   len(asSlice(ch["ovos"])),
		HatchingMax:     asInt(ch["total"]),
	}
}

func idString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return ""
	}
}

func intSlicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
