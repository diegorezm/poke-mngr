package pokeidle

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"poke-mngr/internal/config"
)

const (
	huntMeasureMinSec     = 600.0 // 10 min per tier measurement
	huntMeasureValidLv    = 5
	huntMeasureLoserLv    = 30
	huntMeasureMargin     = 1.3
	huntSwitchHysteresis  = 1.10
	huntMinStayDuration   = 15 * time.Minute
	huntShinyFallbackOrbs = 500.0
)

var (
	sameTypeDiagonal = map[string]float64{
		"FIRE": 0.5, "WATER": 0.5, "ELECTRIC": 0.5, "GRASS": 0.5, "ICE": 0.5,
		"POISON": 0.5, "PSYCHIC": 0.5, "DARK": 0.5, "STEEL": 0.5,
		"GHOST": 2.0, "DRAGON": 2.0,
	}
	stageCatchFactor = [3]float64{2.8669, 3.5745, 4.4681}
)

type tierMeasurement struct {
	XPBase   float64
	Gold     float64
	Sec      float64
	Deaths   int
	Level    int
	LastTick time.Time
}

func (m *tierMeasurement) xpPerSec() float64 {
	if m == nil || m.Sec <= 0 {
		return 0
	}
	return m.XPBase / m.Sec
}

func (m *tierMeasurement) goldPerSec() float64 {
	if m == nil || m.Sec <= 0 {
		return 0
	}
	return m.Gold / m.Sec
}

type deathRecord struct {
	At   time.Time
	Slug string
}

type AutoHuntManager struct {
	mu          sync.Mutex
	accName     string
	sendFn      func(context.Context, any) error
	selectFn    func(context.Context, string) error
	creatures   *CreatureCatalog
	radar       *RadarService
	manualPause *ManualPauseTracker

	typeTable map[string]map[string]float64

	// Tier measurements ("r:<nivel>" or "outland")
	measures      map[string]*tierMeasurement
	retreatUntil  map[int]int // hunt level -> trainer level when retreated
	deaths        []deathRecord
	currentSlug   string
	currentSince  time.Time
	lastDecision  time.Time
	lastOutTierAt time.Time

	// Mode & status
	mode string
	note string

	// Pokédex state
	dexActive    bool
	dexTargetID  int
	dexHuntSlug  string
	dexSec       float64
	dexLastTick  time.Time
	dexCaught    map[int]bool
	dexSkipped   map[int]time.Time
	dexTotalDone int

	// Top Catch state
	tcActive      bool
	tcWeek        string
	tcCount       int
	tcCaught      map[int]bool
	tcExhausted   map[string]bool
	tcClosedNote  string
	tcHuntSlug    string
	tcHuntSince   time.Time
	tcHuntCount   int
	tcActiveSec   float64
	tcLastTick    time.Time
	tcLastAsk     time.Time
	tcPaceHist    [][2]int // [activeSec, count]
}

func NewAutoHuntManager(
	accName string,
	sendFn func(context.Context, any) error,
	selectFn func(context.Context, string) error,
	creatures *CreatureCatalog,
	radar *RadarService,
	manualPause *ManualPauseTracker,
) *AutoHuntManager {
	return &AutoHuntManager{
		accName:      accName,
		sendFn:       sendFn,
		selectFn:     selectFn,
		creatures:    creatures,
		radar:        radar,
		manualPause:  manualPause,
		typeTable:    map[string]map[string]float64{},
		measures:     map[string]*tierMeasurement{},
		retreatUntil: map[int]int{},
		dexCaught:    map[int]bool{},
		dexSkipped:   map[int]time.Time{},
		tcCaught:     map[int]bool{},
		tcExhausted:  map[string]bool{},
	}
}

func (ah *AutoHuntManager) OnWelcome(welcome map[string]any) {
	ah.mu.Lock()
	defer ah.mu.Unlock()
	if tt := asMap(welcome["tabelaTipos"]); tt != nil {
		parsed := make(map[string]map[string]float64, len(tt))
		for atk, rawDef := range tt {
			dm := asMap(rawDef)
			if dm == nil {
				continue
			}
			inner := make(map[string]float64, len(dm))
			for def, mult := range dm {
				inner[strings.ToUpper(def)] = asFloat(mult)
			}
			parsed[strings.ToUpper(atk)] = inner
		}
		ah.typeTable = parsed
	}
}

// HandleTopCatchFrame updates weekly Top Catch species set from `topcatch` server responses.
func (ah *AutoHuntManager) HandleTopCatchFrame(msg map[string]any) {
	if asBool(msg["parcial"]) {
		return
	}
	entries := asSlice(msg["e"])
	if entries == nil {
		return
	}
	week := idString(msg["s"])
	n := asInt(msg["n"])
	if n == 0 {
		n = len(entries)
	}
	caught := make(map[int]bool, len(entries))
	for _, raw := range entries {
		if pair := asSlice(raw); len(pair) > 0 {
			if id := asInt(pair[0]); id > 0 {
				caught[id] = true
			}
		} else if id := asInt(raw); id > 0 {
			caught[id] = true
		}
	}

	ah.mu.Lock()
	defer ah.mu.Unlock()
	if week != "" && week != ah.tcWeek {
		ah.tcWeek = week
		ah.tcExhausted = map[string]bool{}
		ah.tcClosedNote = ""
		ah.tcActiveSec = 0
		ah.tcPaceHist = nil
	}
	ah.tcCount = n
	ah.tcCaught = caught
}

// NoteBattleEvent records kills (boost-normalized XP + gold) and player faints for Auto-Hunt tier metrics.
func (ah *AutoHuntManager) NoteBattleEvent(ev map[string]any, estado map[string]any, hunts []any) {
	kind := asString(ev["k"])
	now := time.Now()
	slug := asString(estado["huntSlug"])

	switch kind {
	case "morte":
		quem := asString(ev["quem"])
		if quem == "selvagem" {
			xp := asInt64(ev["xpTreinador"])
			if xp == 0 {
				xp = asInt64(ev["xp"])
			}
			gold := asInt64(ev["ouro"]) + asInt64(ev["ouroVendaAuto"])
			mult := trainerXPMultiplier(estado)
			key := huntMeasureKey(slug, hunts)
			if key == "" {
				return
			}
			lv := asInt(estado["level"])
			ah.mu.Lock()
			m := ah.measures[key]
			if m == nil {
				m = &tierMeasurement{Level: lv, LastTick: now}
				ah.measures[key] = m
			}
			dt := now.Sub(m.LastTick).Seconds()
			if dt > 0 && dt <= 60 {
				m.Sec += dt
			}
			m.LastTick = now
			m.XPBase += float64(xp) / mult
			m.Gold += float64(gold)
			ah.mu.Unlock()
		} else if quem == "jogador" || quem == "pokemon" {
			ah.mu.Lock()
			ah.deaths = append(ah.deaths, deathRecord{At: now, Slug: slug})
			// Prune deaths older than 15 minutes
			cut := now.Add(-15 * time.Minute)
			i := 0
			for i < len(ah.deaths) && ah.deaths[i].At.Before(cut) {
				i++
			}
			if i > 0 {
				ah.deaths = append(ah.deaths[:0], ah.deaths[i:]...)
			}
			if key := huntMeasureKey(slug, hunts); key != "" {
				if m := ah.measures[key]; m != nil {
					m.Deaths++
				}
			}
			ah.mu.Unlock()
		}

	case "captura":
		if spID := asInt(ev["speciesId"]); spID > 0 && spID <= 1025 {
			ah.mu.Lock()
			ah.dexCaught[spID] = true
			ah.mu.Unlock()
		}
	}
}

func trainerXPMultiplier(estado map[string]any) float64 {
	bx := asMap(estado["bonusXp"])
	tr := asFloat(bx["tr"])
	if tr < 1 || math.IsNaN(tr) || math.IsInf(tr, 0) {
		return 1.0
	}
	return tr
}

func huntMeasureKey(slug string, hunts []any) string {
	for _, raw := range hunts {
		h := asMap(raw)
		if h != nil && asString(h["slug"]) == slug {
			if strings.EqualFold(asString(h["area"]), "outland") {
				return "outland"
			}
			return fmt.Sprintf("r:%d", asInt(h["nivel"]))
		}
	}
	return ""
}

func (ah *AutoHuntManager) Status() (mode, note string) {
	ah.mu.Lock()
	defer ah.mu.Unlock()
	return ah.mode, ah.note
}

// TypeTableSnapshot returns a safe shallow clone of the server's type effectiveness chart.
func (ah *AutoHuntManager) TypeTableSnapshot() map[string]map[string]float64 {
	ah.mu.Lock()
	defer ah.mu.Unlock()
	if len(ah.typeTable) == 0 {
		return nil
	}
	out := make(map[string]map[string]float64, len(ah.typeTable))
	for k, inner := range ah.typeTable {
		cp := make(map[string]float64, len(inner))
		for dk, dv := range inner {
			cp[dk] = dv
		}
		out[k] = cp
	}
	return out
}

// Tick evaluates Pokédex -> Top Catch -> Auto-Hunt (XP/Economy/Outland) and triggers hunt.select / outland.tier if needed.
func (ah *AutoHuntManager) Tick(
	ctx context.Context,
	opts config.AccountOptions,
	estado map[string]any,
	hunts []any,
	outlandTiers []any,
	activePk map[string]any,
) {
	cfg := opts.Automation
	cfg.Normalize()
	if !cfg.AutoHunt && !cfg.AutoPokedex && !cfg.AutoTopCatch {
		ah.mu.Lock()
		ah.mode = ""
		ah.note = ""
		ah.mu.Unlock()
		return
	}
	if len(hunts) == 0 || estado == nil {
		return
	}

	// Never interfere during an active boss or manual pause
	boss := asMap(estado["boss"])
	if asBool(boss["auto"]) || boss["arena"] != nil {
		ah.setMode("paused", "em boss")
		return
	}
	if ah.manualPause != nil && ah.manualPause.IsHuntPaused() {
		ah.setMode("paused", "pausa seletiva (manual)")
		return
	}

	now := time.Now()
	curSlug := asString(estado["huntSlug"])
	ah.mu.Lock()
	if curSlug != ah.currentSlug {
		ah.currentSlug = curSlug
		ah.currentSince = now
	}
	if !ah.lastDecision.IsZero() && now.Sub(ah.lastDecision) < 12*time.Second {
		ah.mu.Unlock()
		return
	}
	ah.lastDecision = now
	ah.mu.Unlock()

	// Check death retreat on current hunt
	lv := asInt(estado["level"])
	if curH := findHuntBySlug(hunts, curSlug); curH != nil && !strings.EqualFold(asString(curH["area"]), "outland") {
		deaths10m := ah.countDeaths(curSlug, 10*time.Minute)
		if deaths10m >= cfg.HuntRetreatDeaths {
			curLv := asInt(curH["nivel"])
			ah.mu.Lock()
			prev := ah.retreatUntil[curLv]
			if lv > prev {
				ah.retreatUntil[curLv] = lv + 5
				log.Printf("[%s] auto-hunt: %d desmaios em 10 min no degrau %d → recuando até Nv %d", ah.accName, deaths10m, curLv, lv+5)
			}
			ah.mu.Unlock()
		}
	}

	// Priority 1: Auto-Pokédex
	if cfg.AutoPokedex {
		if slug, note := ah.tickPokedex(now, opts, cfg, estado, hunts, activePk); slug != "" {
			ah.setMode("pokedex", note)
			if slug != curSlug {
				_ = ah.selectFn(ctx, slug)
			}
			return
		}
	}

	// Priority 2: Auto-Top Catch
	if cfg.AutoTopCatch {
		if slug, note := ah.tickTopCatch(ctx, now, cfg, estado, hunts); slug != "" {
			ah.setMode("topcatch", note)
			if slug != curSlug {
				_ = ah.selectFn(ctx, slug)
			}
			return
		}
	}

	// Priority 3: Auto-Hunt (Outland / Economy / Best XP tier + Type + Shiny Value)
	if !cfg.AutoHunt {
		ah.setMode("", "")
		return
	}

	targetSlug, targetMode, targetNote, wantOutlandTier := ah.pickBestHunt(now, cfg, estado, hunts, outlandTiers, activePk)
	ah.setMode(targetMode, targetNote)

	if targetSlug != "" && targetSlug != curSlug {
		log.Printf("[%s] auto-hunt (%s): trocando %s → %s (%s)", ah.accName, targetMode, curSlug, targetSlug, targetNote)
		_ = ah.selectFn(ctx, targetSlug)
		return
	}

	if wantOutlandTier > 0 && targetSlug == curSlug {
		curTier := asInt(estado["outlandTier"])
		if curTier != wantOutlandTier {
			ah.mu.Lock()
			ok := now.Sub(ah.lastOutTierAt) >= time.Minute
			if ok {
				ah.lastOutTierAt = now
			}
			ah.mu.Unlock()
			if ok {
				log.Printf("[%s] auto-hunt: ajustando Outland para Tier %d", ah.accName, wantOutlandTier)
				_ = ah.sendFn(ctx, map[string]any{"t": "outland.tier", "tier": wantOutlandTier})
			}
		}
	}
}

func (ah *AutoHuntManager) setMode(mode, note string) {
	ah.mu.Lock()
	ah.mode = mode
	ah.note = note
	ah.mu.Unlock()
}

func (ah *AutoHuntManager) countDeaths(slug string, window time.Duration) int {
	cut := time.Now().Add(-window)
	ah.mu.Lock()
	defer ah.mu.Unlock()
	n := 0
	for _, d := range ah.deaths {
		if d.Slug == slug && !d.At.Before(cut) {
			n++
		}
	}
	return n
}

func (ah *AutoHuntManager) activeRegions(lv int, hunts []any) map[string]bool {
	minByArea := map[string]int{}
	for _, raw := range hunts {
		h := asMap(raw)
		if h == nil {
			continue
		}
		area := strings.ToLower(asString(h["area"]))
		if area == "" || area == "outland" {
			continue
		}
		req := asInt(h["nivel"])
		if cur, ok := minByArea[area]; !ok || req < cur {
			minByArea[area] = req
		}
	}
	out := map[string]bool{}
	for area, minLv := range minByArea {
		if lv >= minLv {
			out[area] = true
		}
	}
	return out
}

func (ah *AutoHuntManager) huntLevelCap(cfg config.AutomationConfig, estado map[string]any, activePk map[string]any) int {
	lv := asInt(estado["level"])
	capLv := lv - cfg.HuntLevelMargin
	if pkLv := asInt(activePk["level"]); pkLv > 0 && cfg.HuntAbovePokemon > 0 {
		if pkCap := pkLv + cfg.HuntAbovePokemon; pkCap < capLv {
			capLv = pkCap
		}
	}
	if capLv < 1 {
		capLv = 1
	}
	return capLv
}

func (ah *AutoHuntManager) pickBestHunt(
	now time.Time,
	cfg config.AutomationConfig,
	estado map[string]any,
	hunts []any,
	outlandTiers []any,
	activePk map[string]any,
) (slug string, mode string, note string, outTier int) {
	lv := asInt(estado["level"])
	gold := asInt64(estado["gold"])
	ecoMode := cfg.EconomyGoldFloor > 0 && gold < cfg.EconomyGoldFloor
	regs := ah.activeRegions(lv, hunts)
	capLv := ah.huntLevelCap(cfg, estado, activePk)

	// Group normal hunts by level tier
	byTier := map[int][]map[string]any{}
	var tiers []int
	ah.mu.Lock()
	retreated := make(map[int]int, len(ah.retreatUntil))
	for k, v := range ah.retreatUntil {
		retreated[k] = v
	}
	ah.mu.Unlock()

	for _, raw := range hunts {
		h := asMap(raw)
		if h == nil {
			continue
		}
		area := strings.ToLower(asString(h["area"]))
		if area == "outland" || !regs[area] {
			continue
		}
		req := asInt(h["nivel"])
		if req > capLv {
			continue
		}
		if untilLv, ok := retreated[req]; ok && lv < untilLv {
			continue
		}
		if _, exists := byTier[req]; !exists {
			tiers = append(tiers, req)
		}
		byTier[req] = append(byTier[req], h)
	}
	if len(tiers) == 0 {
		return "", "xp", "nenhuma hunt elegível", 0
	}
	sort.Sort(sort.Reverse(sort.IntSlice(tiers)))

	// Choose best among top 2 tiers via measured XP/h (or Gold/h in economy mode)
	top := tiers
	if len(top) > 2 {
		top = top[:2]
	}
	chosenTier := ah.chooseBestTier(top, lv, ecoMode, now)

	// Outland window check (only outside economy mode)
	if !ecoMode && cfg.HuntOutlandFrom > 0 && lv >= cfg.HuntOutlandFrom && lv <= cfg.HuntOutlandTo {
		if outHunt := findOutlandHunt(hunts); outHunt != nil {
			bestTier := highestUnlockedOutlandTier(lv, outlandTiers)
			ah.mu.Lock()
			mOut := ah.measures["outland"]
			mNorm := ah.measures[fmt.Sprintf("r:%d", chosenTier)]
			ah.mu.Unlock()
			outValid := mOut != nil && mOut.Sec >= huntMeasureMinSec && mOut.Level >= lv-huntMeasureValidLv
			normValid := mNorm != nil && mNorm.Sec >= huntMeasureMinSec && mNorm.Level >= lv-huntMeasureValidLv
			if !outValid || !normValid || mOut.xpPerSec() >= mNorm.xpPerSec() {
				return asString(outHunt["slug"]), "outland", fmt.Sprintf("Outland T%d (Nv %d–%d)", bestTier, cfg.HuntOutlandFrom, cfg.HuntOutlandTo), bestTier
			}
		}
	}

	// Within chosenTier, rank by Type effectiveness and Shiny value
	cands := byTier[chosenTier]
	curSlug := asString(estado["huntSlug"])
	bestH := ah.pickHuntWithinTier(cands, curSlug, activePk, cfg)
	if bestH == nil {
		return "", "xp", "", 0
	}
	if ecoMode {
		return asString(bestH["slug"]), "economy", fmt.Sprintf("economia (ouro < %d) · degrau %d", cfg.EconomyGoldFloor, chosenTier), 0
	}
	return asString(bestH["slug"]), "xp", fmt.Sprintf("degrau %d · %s", chosenTier, asString(bestH["nome"])), 0
}

func (ah *AutoHuntManager) chooseBestTier(cands []int, lv int, ecoMode bool, now time.Time) int {
	if len(cands) == 1 {
		return cands[0]
	}
	ah.mu.Lock()
	defer ah.mu.Unlock()

	metric := func(tier int) (val float64, valid bool) {
		m := ah.measures[fmt.Sprintf("r:%d", tier)]
		if m == nil || m.Sec < huntMeasureMinSec {
			return 0, false
		}
		if m.Level < lv-huntMeasureValidLv {
			return 0, false
		}
		if ecoMode {
			return m.goldPerSec(), true
		}
		return m.xpPerSec(), true
	}

	topTier, lowTier := cands[0], cands[1]
	topVal, topOK := metric(topTier)
	lowVal, lowOK := metric(lowTier)

	// Skip re-measuring lower tier if it previously lost by >= 30% within the last 30 levels
	if !ecoMode && topOK && !lowOK {
		if mLow := ah.measures[fmt.Sprintf("r:%d", lowTier)]; mLow != nil && mLow.Sec >= huntMeasureMinSec && mLow.Level >= lv-huntMeasureLoserLv {
			prevLow := mLow.xpPerSec()
			if prevLow <= 0 || topVal >= prevLow*huntMeasureMargin {
				return topTier
			}
		}
	}

	if !topOK {
		return topTier
	}
	if !lowOK {
		return lowTier
	}

	// Both measured: apply hysteresis + minimum stay duration
	best := topTier
	if lowVal > topVal {
		best = lowTier
	}
	if !ah.currentSince.IsZero() && now.Sub(ah.currentSince) < huntMinStayDuration {
		// Keep current tier if it's one of the candidates
		if curKey := fmt.Sprintf("r:%d", topTier); ah.measures[curKey] != nil && topVal >= lowVal/huntSwitchHysteresis {
			return topTier
		}
	}
	if best == lowTier && lowVal < topVal*huntSwitchHysteresis {
		return topTier
	}
	return best
}

func (ah *AutoHuntManager) pickHuntWithinTier(cands []map[string]any, curSlug string, activePk map[string]any, cfg config.AutomationConfig) map[string]any {
	if len(cands) == 0 {
		return nil
	}
	if len(cands) == 1 {
		return cands[0]
	}

	type scored struct {
		h     map[string]any
		typeS float64
		valS  float64
	}
	list := make([]scored, 0, len(cands))
	bestType := 0.0
	for _, h := range cands {
		ts := 1.0
		if cfg.HuntByType {
			ts = ah.typeScore(h, activePk)
		}
		vs := 0.0
		if cfg.HuntByShinyValue {
			vs = ah.shinyValueScore(h)
		}
		if ts > bestType {
			bestType = ts
		}
		list = append(list, scored{h: h, typeS: ts, valS: vs})
	}

	// Filter to good-type hunts (within 10% of best type score)
	var good []scored
	for _, s := range list {
		if !cfg.HuntByType || s.typeS >= bestType*0.90 {
			good = append(good, s)
		}
	}
	if len(good) == 0 {
		good = list
	}

	if cfg.HuntByShinyValue {
		sort.Slice(good, func(i, j int) bool {
			if good[i].valS != good[j].valS {
				return good[i].valS > good[j].valS
			}
			return good[i].typeS > good[j].typeS
		})
		// Only switch away from current hunt if candidate is >= 10% more valuable
		for _, g := range good {
			if asString(g.h["slug"]) == curSlug && g.valS*1.10 >= good[0].valS {
				return g.h
			}
		}
		return good[0].h
	}

	sort.Slice(good, func(i, j int) bool { return good[i].typeS > good[j].typeS })
	for _, g := range good {
		if asString(g.h["slug"]) == curSlug && g.typeS*1.05 >= good[0].typeS {
			return g.h
		}
	}
	return good[0].h
}

func (ah *AutoHuntManager) effectiveness(atk, def1, def2 string) float64 {
	ah.mu.Lock()
	tab := ah.typeTable
	ah.mu.Unlock()

	one := func(a, d string) float64 {
		a = strings.ToUpper(strings.TrimSpace(a))
		d = strings.ToUpper(strings.TrimSpace(d))
		if a == "" || d == "" {
			return 1.0
		}
		if a == d {
			if v, ok := sameTypeDiagonal[a]; ok {
				return v
			}
			return 1.0
		}
		if row := tab[a]; row != nil {
			if v, ok := row[d]; ok {
				return v
			}
		}
		return 1.0
	}
	v := one(atk, def1)
	if def2 != "" && !strings.EqualFold(def2, def1) {
		v *= one(atk, def2)
	}
	return v
}

func (ah *AutoHuntManager) typeScore(h map[string]any, activePk map[string]any) float64 {
	if activePk == nil || ah.creatures == nil {
		return 1.0
	}
	var myTypes []string
	for _, raw := range asSlice(activePk["tipos"]) {
		if s := strings.ToUpper(asString(raw)); s != "" {
			myTypes = append(myTypes, s)
		}
	}
	if len(myTypes) == 0 {
		if cm, ok := ah.creatures.Get(asInt(activePk["speciesId"])); ok {
			myTypes = cm.Types
		}
	}
	if len(myTypes) == 0 {
		return 1.0
	}
	myT1 := myTypes[0]
	myT2 := ""
	if len(myTypes) > 1 {
		myT2 = myTypes[1]
	}

	var sum, weight float64
	for _, raw := range asSlice(h["especies"]) {
		e := asMap(raw)
		if e == nil {
			continue
		}
		cm, ok := ah.creatures.Get(asInt(e["pokeId"]))
		if !ok || len(cm.Types) == 0 {
			continue
		}
		t1 := cm.Types[0]
		t2 := ""
		if len(cm.Types) > 1 {
			t2 = cm.Types[1]
		}
		deal := 0.0
		for _, mt := range myTypes {
			if eff := ah.effectiveness(mt, t1, t2); eff > deal {
				deal = eff
			}
		}
		take := 0.0
		for _, et := range cm.Types {
			if eff := ah.effectiveness(et, myT1, myT2); eff > take {
				take = eff
			}
		}
		if take < 0.25 {
			take = 0.25
		}
		pts := asFloat(e["pontos"])
		if pts <= 0 {
			pts = 1
		}
		sum += pts * (deal / take)
		weight += pts
	}
	if weight == 0 {
		return 1.0
	}
	return sum / weight
}

func (ah *AutoHuntManager) shinyValueScore(h map[string]any) float64 {
	if ah.creatures == nil {
		return 0
	}
	var sum, weight float64
	for _, raw := range asSlice(h["especies"]) {
		e := asMap(raw)
		if e == nil {
			continue
		}
		pid := asInt(e["pokeId"])
		cm, ok := ah.creatures.Get(pid)
		if !ok {
			continue
		}
		stage := ah.creatures.StageOf(pid)
		if stage < 0 || stage > 2 {
			stage = 0
		}
		val := ah.radar.ShinyMedian14d(cm.Name, huntShinyFallbackOrbs)
		pts := asFloat(e["pontos"])
		if pts <= 0 {
			pts = 1
		}
		sum += pts * val * (stageCatchFactor[0] / stageCatchFactor[stage])
		weight += pts
	}
	if weight == 0 {
		return 0
	}
	return sum / weight
}

func (ah *AutoHuntManager) tickPokedex(
	now time.Time,
	opts config.AccountOptions,
	cfg config.AutomationConfig,
	estado map[string]any,
	hunts []any,
	activePk map[string]any,
) (string, string) {
	if ah.creatures == nil || !ah.creatures.Loaded() {
		return "", ""
	}
	if !opts.AutoCatch {
		return "", ""
	}
	if cfg.PokedexPauseOnBoost && hasActiveXPBoost(estado, now) {
		return "", ""
	}

	// Sync caught species from estado.pokedex
	ah.mu.Lock()
	for k, raw := range asMap(estado["pokedex"]) {
		if dm := asMap(raw); dm != nil && asInt(dm["c"]) > 0 {
			var id int
			if _, err := fmt.Sscanf(k, "%d", &id); err == nil && id > 0 && id <= 1025 {
				ah.dexCaught[id] = true
			}
		}
	}
	dt := 0.0
	if !ah.dexLastTick.IsZero() {
		dt = math.Min(now.Sub(ah.dexLastTick).Seconds(), 120)
	}
	ah.dexLastTick = now

	if ah.dexTargetID > 0 && ah.dexCaught[ah.dexTargetID] {
		ah.dexTotalDone++
		log.Printf("[%s] pokédex: ✓ espécie #%d capturada em %.0f min", ah.accName, ah.dexTargetID, ah.dexSec/60)
		ah.dexTargetID = 0
		ah.dexHuntSlug = ""
		ah.dexSec = 0
	}

	if ah.dexTargetID > 0 {
		if asString(estado["huntSlug"]) == ah.dexHuntSlug && !asBool(estado["noCentro"]) {
			ah.dexSec += dt
		}
		targetID := ah.dexTargetID
		targetSlug := ah.dexHuntSlug
		sec := ah.dexSec
		ah.mu.Unlock()

		deaths := ah.countDeaths(targetSlug, 10*time.Minute)
		if sec >= float64(cfg.PokedexMaxMin*60) || deaths >= cfg.HuntRetreatDeaths {
			ah.mu.Lock()
			ah.dexSkipped[targetID] = now.Add(24 * time.Hour)
			ah.dexTargetID = 0
			ah.dexHuntSlug = ""
			ah.dexSec = 0
			ah.mu.Unlock()
			log.Printf("[%s] pokédex: pulando espécie #%d por 24h (tempo=%.0fm, mortes=%d)", ah.accName, targetID, sec/60, deaths)
		} else {
			name := fmt.Sprintf("#%d", targetID)
			if cm, ok := ah.creatures.Get(targetID); ok && cm.Name != "" {
				name = cm.Name
			}
			return targetSlug, fmt.Sprintf("Dex: %s (%.0f/%d min)", name, sec/60, cfg.PokedexMaxMin)
		}
		ah.mu.Lock()
	}

	// Prune expired skips and pick lowest-level uncaught species
	for id, until := range ah.dexSkipped {
		if !now.Before(until) {
			delete(ah.dexSkipped, id)
		}
	}
	caughtCopy := make(map[int]bool, len(ah.dexCaught))
	for id := range ah.dexCaught {
		caughtCopy[id] = true
	}
	skippedCopy := make(map[int]bool, len(ah.dexSkipped))
	for id := range ah.dexSkipped {
		skippedCopy[id] = true
	}
	ah.mu.Unlock()

	lv := asInt(estado["level"])
	capLv := ah.huntLevelCap(cfg, estado, activePk)
	regs := ah.activeRegions(lv, hunts)
	type dexCand struct {
		speciesID int
		huntSlug  string
		huntLv    int
	}
	bestBySpecies := map[int]dexCand{}
	for _, raw := range hunts {
		h := asMap(raw)
		if h == nil {
			continue
		}
		area := strings.ToLower(asString(h["area"]))
		if area == "outland" || !regs[area] {
			continue
		}
		hLv := asInt(h["nivel"])
		if hLv > capLv {
			continue
		}
		for _, er := range asSlice(h["especies"]) {
			e := asMap(er)
			if e == nil {
				continue
			}
			pid := asInt(e["pokeId"])
			if pid <= 0 || pid > 1025 || caughtCopy[pid] || skippedCopy[pid] {
				continue
			}
			prev, exists := bestBySpecies[pid]
			if !exists || hLv < prev.huntLv {
				bestBySpecies[pid] = dexCand{speciesID: pid, huntSlug: asString(h["slug"]), huntLv: hLv}
			}
		}
	}
	if len(bestBySpecies) == 0 {
		return "", ""
	}
	cands := make([]dexCand, 0, len(bestBySpecies))
	for _, c := range bestBySpecies {
		cands = append(cands, c)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].huntLv != cands[j].huntLv {
			return cands[i].huntLv < cands[j].huntLv
		}
		return cands[i].speciesID < cands[j].speciesID
	})

	curSlug := asString(estado["huntSlug"])
	chosen := cands[0]
	for _, c := range cands {
		if c.huntSlug == curSlug {
			chosen = c
			break
		}
	}

	ah.mu.Lock()
	ah.dexActive = true
	ah.dexTargetID = chosen.speciesID
	ah.dexHuntSlug = chosen.huntSlug
	ah.dexSec = 0
	ah.mu.Unlock()

	name := fmt.Sprintf("#%d", chosen.speciesID)
	if cm, ok := ah.creatures.Get(chosen.speciesID); ok && cm.Name != "" {
		name = cm.Name
	}
	return chosen.huntSlug, fmt.Sprintf("Dex: %s (%d faltam)", name, len(cands))
}

func (ah *AutoHuntManager) tickTopCatch(
	ctx context.Context,
	now time.Time,
	cfg config.AutomationConfig,
	estado map[string]any,
	hunts []any,
) (string, string) {
	ah.mu.Lock()
	askGap := 30 * time.Minute
	if ah.tcActive {
		askGap = 2 * time.Minute
	}
	shouldAsk := ah.tcLastAsk.IsZero() || now.Sub(ah.tcLastAsk) >= askGap
	if shouldAsk {
		ah.tcLastAsk = now
	}
	dt := 0.0
	if !ah.tcLastTick.IsZero() {
		dt = math.Min(now.Sub(ah.tcLastTick).Seconds(), 120)
	}
	ah.tcLastTick = now
	if ah.tcActive {
		ah.tcActiveSec += dt
	}
	hasData := len(ah.tcCaught) > 0 || ah.tcWeek != ""
	ah.mu.Unlock()

	if shouldAsk {
		_ = ah.sendFn(ctx, map[string]any{"t": "topcatch.pedir"})
	}
	if !hasData {
		return "", ""
	}
	if cfg.TopCatchPauseOnBoost && hasActiveXPBoost(estado, now) {
		ah.mu.Lock()
		ah.tcActive = false
		ah.mu.Unlock()
		return "", ""
	}

	ah.mu.Lock()
	if ah.tcActive && ah.tcHuntSlug != "" {
		if ah.tcCount != ah.tcHuntCount {
			ah.tcHuntSince = now
			ah.tcHuntCount = ah.tcCount
		} else if now.Sub(ah.tcHuntSince) > 20*time.Minute {
			ah.tcExhausted[ah.tcHuntSlug] = true
			ah.tcHuntSlug = ""
		}
	}
	if ah.tcActive {
		secInt := int(math.Round(ah.tcActiveSec))
		ah.tcPaceHist = append(ah.tcPaceHist, [2]int{secInt, ah.tcCount})
		filtered := ah.tcPaceHist[:0]
		for _, pt := range ah.tcPaceHist {
			if secInt-pt[0] <= 3600 {
				filtered = append(filtered, pt)
			}
		}
		ah.tcPaceHist = filtered
	}

	lowPace := ah.tcActive && len(ah.tcPaceHist) > 0 && (int(ah.tcActiveSec)-ah.tcPaceHist[0][0]) >= 3500 && (ah.tcCount-ah.tcPaceHist[0][1]) < cfg.TopCatchMinPerHour
	if ah.tcCount >= cfg.TopCatchTarget {
		ah.tcClosedNote = fmt.Sprintf("meta %d atingida", cfg.TopCatchTarget)
	} else if ah.tcActiveSec >= float64(cfg.TopCatchMaxHours*3600) {
		ah.tcClosedNote = fmt.Sprintf("limite %dh atingido", cfg.TopCatchMaxHours)
	} else if lowPace {
		ah.tcClosedNote = fmt.Sprintf("ritmo < %d/h", cfg.TopCatchMinPerHour)
	}
	if ah.tcClosedNote != "" {
		ah.tcActive = false
		ah.mu.Unlock()
		return "", ""
	}

	ah.tcActive = true
	caught := make(map[int]bool, len(ah.tcCaught))
	for k := range ah.tcCaught {
		caught[k] = true
	}
	exhausted := make(map[string]bool, len(ah.tcExhausted))
	for k := range ah.tcExhausted {
		exhausted[k] = true
	}
	tcCount := ah.tcCount
	ah.mu.Unlock()

	lv := asInt(estado["level"])
	type tcCand struct {
		slug    string
		name    string
		level   int
		missing int
		frac    float64
	}
	var cands []tcCand
	for _, raw := range hunts {
		h := asMap(raw)
		if h == nil || strings.EqualFold(asString(h["area"]), "outland") {
			continue
		}
		hSlug := asString(h["slug"])
		hLv := asInt(h["nivel"])
		if hLv > lv-cfg.HuntLevelMargin || exhausted[hSlug] {
			continue
		}
		var totPts, missPts float64
		missCount := 0
		for _, er := range asSlice(h["especies"]) {
			e := asMap(er)
			if e == nil {
				continue
			}
			pts := asFloat(e["pontos"])
			if pts <= 0 {
				pts = 1
			}
			totPts += pts
			pid := asInt(e["pokeId"])
			if pid > 0 && pid <= 1025 && !caught[pid] {
				missCount++
				missPts += pts
			}
		}
		if missCount > 0 && totPts > 0 {
			cands = append(cands, tcCand{
				slug:    hSlug,
				name:    asString(h["nome"]),
				level:   hLv,
				missing: missCount,
				frac:    missPts / totPts,
			})
		}
	}
	if len(cands) == 0 {
		return "", ""
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].frac != cands[j].frac {
			return cands[i].frac > cands[j].frac
		}
		if cands[i].missing != cands[j].missing {
			return cands[i].missing > cands[j].missing
		}
		return cands[i].level < cands[j].level
	})

	curSlug := asString(estado["huntSlug"])
	chosen := cands[0]
	for _, c := range cands {
		if c.slug == curSlug && c.frac >= cands[0].frac*0.80 {
			chosen = c
			break
		}
	}

	ah.mu.Lock()
	if ah.tcHuntSlug != chosen.slug {
		ah.tcHuntSlug = chosen.slug
		ah.tcHuntSince = now
		ah.tcHuntCount = tcCount
	}
	ah.mu.Unlock()
	return chosen.slug, fmt.Sprintf("Top Catch: %d/%d (%s)", tcCount, cfg.TopCatchTarget, chosen.name)
}

func hasActiveXPBoost(estado map[string]any, now time.Time) bool {
	boosts := asMap(asMap(estado["loja"])["boosts"])
	if boosts == nil {
		return false
	}
	nowMs := now.UnixMilli()
	return asInt64(boosts["xp"]) > nowMs || asInt64(boosts["pokexp"]) > nowMs
}

func findHuntBySlug(hunts []any, slug string) map[string]any {
	for _, raw := range hunts {
		if h := asMap(raw); h != nil && asString(h["slug"]) == slug {
			return h
		}
	}
	return nil
}

func findOutlandHunt(hunts []any) map[string]any {
	for _, raw := range hunts {
		if h := asMap(raw); h != nil && strings.EqualFold(asString(h["area"]), "outland") {
			return h
		}
	}
	return nil
}

func highestUnlockedOutlandTier(lv int, tiers []any) int {
	best := 1
	for _, raw := range tiers {
		t := asMap(raw)
		if t == nil {
			continue
		}
		req := asInt(t["nivel"])
		num := asInt(t["tier"])
		if req <= lv && num > best {
			best = num
		}
	}
	return best
}
