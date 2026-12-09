package pokeidle

import (
	"context"
	"testing"
	"time"

	"poke-mngr/internal/config"
)

func TestIsSafeToSacrificeGuards(t *testing.T) {
	cat := NewCreatureCatalog()
	cat.mu.Lock()
	cat.byID[10] = CreatureMeta{PokeID: 10, Name: "Caterpie", Rarity: "COMMON"}
	cat.byID[150] = CreatureMeta{PokeID: 150, Name: "Mewtwo", Rarity: "LEGENDARY"}
	cat.byID[149] = CreatureMeta{PokeID: 149, Name: "Dragonite", Rarity: "EPIC"}
	cat.mu.Unlock()

	baseSafe := func() map[string]any {
		return map[string]any{
			"id":        101,
			"speciesId": 10,
			"slot":      nil,
			"caughtBy":  "Ash",
			"level":     35,
			"potencia":  2,
			"nota":      4.1,
		}
	}

	if !IsSafeToSacrifice(baseSafe(), 1, "Ash", nil, cat, 5.0) {
		t.Fatalf("expected safe common depot capture to be eligible for sacrifice")
	}

	cases := []struct {
		name   string
		mutate func(m map[string]any)
		locked map[int]bool
	}{
		{"active pokemon", func(m map[string]any) { m["id"] = 1 }, nil},
		{"in team slot", func(m map[string]any) { m["slot"] = 2 }, nil},
		{"locked pokemon", func(m map[string]any) {}, map[int]bool{101: true}},
		{"not caught by owner", func(m map[string]any) { m["caughtBy"] = "Gary" }, nil},
		{"shiny", func(m map[string]any) { m["shiny"] = true }, nil},
		{"starter", func(m map[string]any) { m["starter"] = true }, nil},
		{"potencia 4+", func(m map[string]any) { m["potencia"] = 4 }, nil},
		{"level 80+", func(m map[string]any) { m["level"] = 80 }, nil},
		{"held item", func(m map[string]any) { m["heldItemId"] = 70010 }, nil},
		{"tmAoE", func(m map[string]any) { m["tmAoe"] = true }, nil},
		{"legendary rarity", func(m map[string]any) { m["speciesId"] = 150 }, nil},
		{"epic rarity", func(m map[string]any) { m["speciesId"] = 149 }, nil},
		{"grade above max", func(m map[string]any) { m["nota"] = 5.2 }, nil},
		{"grade below 3.5", func(m map[string]any) { m["nota"] = 3.2 }, nil},
	}

	for _, tc := range cases {
		m := baseSafe()
		tc.mutate(m)
		if IsSafeToSacrifice(m, 1, "Ash", tc.locked, cat, 5.0) {
			t.Fatalf("case %q should have been blocked from sacrifice", tc.name)
		}
	}

	// Unloaded catalog must block all sacrifices
	emptyCat := NewCreatureCatalog()
	if IsSafeToSacrifice(baseSafe(), 1, "Ash", nil, emptyCat, 5.0) {
		t.Fatalf("expected unloaded catalog to block sacrifice")
	}
}

func TestShinyRulerFeesAndDecision(t *testing.T) {
	// Progressive Orb fee brackets: 13% up to 500, 10% 501..5000, 7.5% >5000
	if got := OrbPokemonFee(500); got != 65 {
		t.Fatalf("fee(500) = %d, want 65", got)
	}
	if got := OrbPokemonFee(1000); got != 115 {
		t.Fatalf("fee(1000) = %d, want 115 (65 + 50)", got)
	}
	if got := OrbPokemonFee(6000); got != 590 {
		t.Fatalf("fee(6000) = %d, want 590 (65 + 450 + 75)", got)
	}
	for _, target := range []int64{100, 500, 1200, 5500} {
		p := PriceForNetOrbs(target)
		if OrbPokemonNet(p) < target || OrbPokemonNet(p-1) >= target {
			t.Fatalf("PriceForNetOrbs(%d) = %d invalid (net=%d, net(p-1)=%d)", target, p, OrbPokemonNet(p), OrbPokemonNet(p-1))
		}
	}

	nowMs := time.Now().UnixMilli()
	sales := []ShinySale{
		{ID: "1", Gross: 2000, AtMs: nowMs - 3600_000, Ficha: ShinyFicha{Name: "Larvitar", Level: 50, Potencia: 2, Grade: 4.0}},
		{ID: "2", Gross: 2400, AtMs: nowMs - 7200_000, Ficha: ShinyFicha{Name: "Larvitar", Level: 55, Potencia: 2, Grade: 4.2}},
		{ID: "3", Gross: 2800, AtMs: nowMs - 10800_000, Ficha: ShinyFicha{Name: "Larvitar", Level: 60, Potencia: 2, Grade: 4.5}},
		{ID: "4", Gross: 2200, AtMs: nowMs - 14400_000, Ficha: ShinyFicha{Name: "Larvitar", Level: 52, Potencia: 2, Grade: 4.1}},
	}
	cfg := DefaultShinyRulerConfig()
	targetFicha := ShinyFicha{Name: "Larvitar", Level: 55, Potencia: 2, Grade: 4.2}

	// Steep bargain (900 Orbs vs ~2400 ref) should buy
	cheap := ShouldBuyShiny(900, targetFicha, sales, nil, nowMs, cfg, nil)
	if !cheap.Buy || cheap.ExpectedProfit <= 0 {
		t.Fatalf("expected bargain listing to buy, got %+v", cheap)
	}

	// Same bargain capped by a cheap comparable competitor (1050 Orbs) must NOT buy
	comps := []ShinyCompetitor{
		{Price: 1050, Ficha: ShinyFicha{Name: "Larvitar", Level: 56, Potencia: 2, Grade: 4.2}},
	}
	capped := ShouldBuyShiny(900, targetFicha, sales, comps, nowMs, cfg, nil)
	if capped.Buy {
		t.Fatalf("expected competitor cap to reject marginal buy, got %+v", capped)
	}

	// Overpriced listing (2300 Orbs) must NOT buy
	expensive := ShouldBuyShiny(2300, targetFicha, sales, nil, nowMs, cfg, nil)
	if expensive.Buy {
		t.Fatalf("expected fair/overpriced listing not to buy, got %+v", expensive)
	}
}

func TestManualPauseSelectiveScopes(t *testing.T) {
	mp := NewManualPauseTracker()
	if mp.Snapshot().AnyActive {
		t.Fatalf("expected no pause initially")
	}

	mp.NoteUserAction("hunt.select", map[string]any{"slug": "kanto-viridian"})
	if !mp.IsHuntPaused() || mp.IsTeamPaused() || mp.IsAutoPaused() {
		t.Fatalf("hunt.select should pause only hunt")
	}

	mp.NoteUserAction("team.active", map[string]any{"pokemonId": 10})
	if !mp.IsTeamPaused() || mp.IsAutoPaused() {
		t.Fatalf("team.active should pause team without pausing autos")
	}

	mp.NoteUserAction("auto.set", map[string]any{})
	if !mp.IsAutoPaused() {
		t.Fatalf("auto.set should pause native autos")
	}

	mp.Clear("hunt")
	if mp.IsHuntPaused() || !mp.IsTeamPaused() {
		t.Fatalf("clearing hunt scope should keep team paused")
	}

	mp.Clear("all")
	if mp.Snapshot().AnyActive {
		t.Fatalf("clearing all should reset every pause")
	}
}

func TestWeeklyRaidWindowBRT(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	// Tuesday 13:00 BRT -> open
	tueOpen := time.Date(2026, 12, 8, 13, 0, 0, 0, brt)
	if wk, open := WeeklyRaidWindow(tueOpen); !open || wk != "2026-12-08" {
		t.Fatalf("Tue 13:00 BRT = (%s, %v), want (2026-12-08, true)", wk, open)
	}
	// Monday 15:00 BRT -> still open for previous Tuesday's week
	monOpen := time.Date(2026, 12, 14, 15, 0, 0, 0, brt)
	if wk, open := WeeklyRaidWindow(monOpen); !open || wk != "2026-12-08" {
		t.Fatalf("Mon 15:00 BRT = (%s, %v), want (2026-12-08, true)", wk, open)
	}
	// Monday 18:00 BRT -> closed until Tuesday 12:00
	monClosed := time.Date(2026, 12, 14, 18, 0, 0, 0, brt)
	if _, open := WeeklyRaidWindow(monClosed); open {
		t.Fatalf("Mon 18:00 BRT should be closed")
	}
}

func TestPvpBuilderBoardPlacementAndCatchTriage(t *testing.T) {
	all := map[int]CreatureMeta{
		// Frontline tank melee (Range 1)
		143: {PokeID: 143, Name: "Snorlax", Rarity: "COMMON", Looktype: 143, Types: []string{"NORMAL"}, BaseHP: 160, BaseAtk: 110, BaseDef: 65, BaseSpAtk: 65, BaseSpDef: 110, BaseSpeed: 30},
		// Long-range glass cannon (Range 4: spAtk 135 - max(hp=55,atk=50)=55 => gap=80 >= 50)
		65: {PokeID: 65, Name: "Alakazam", Rarity: "COMMON", Looktype: 65, Types: []string{"PSYCHIC"}, BaseHP: 55, BaseAtk: 50, BaseDef: 45, BaseSpAtk: 135, BaseSpDef: 95, BaseSpeed: 120},
		// Pre-evo Larvitar -> Tyranitar (strong projected PvP)
		246: {PokeID: 246, Name: "Larvitar", Rarity: "COMMON", Looktype: 246, Types: []string{"ROCK", "GROUND"}, BaseHP: 50, BaseAtk: 64, BaseDef: 50, BaseSpAtk: 45, BaseSpDef: 50, BaseSpeed: 41, EvolvesToID: 248, EvolveLevel: 55},
		248: {PokeID: 248, Name: "Tyranitar", Rarity: "COMMON", Looktype: 248, Types: []string{"ROCK", "DARK"}, BaseHP: 100, BaseAtk: 134, BaseDef: 110, BaseSpAtk: 95, BaseSpDef: 100, BaseSpeed: 61},
		// Weak filler
		10:  {PokeID: 10, Name: "Caterpie", Rarity: "COMMON", Looktype: 10, Types: []string{"BUG"}, BaseHP: 45, BaseAtk: 30, BaseDef: 35, BaseSpAtk: 20, BaseSpDef: 20, BaseSpeed: 45},
		150: {PokeID: 150, Name: "Mewtwo", Rarity: "LEGENDARY", Looktype: 150, Types: []string{"PSYCHIC"}, BaseHP: 106, BaseAtk: 110, BaseDef: 90, BaseSpAtk: 154, BaseSpDef: 90, BaseSpeed: 130},
	}

	makePk := func(id, spID, lv int, nota float64, shiny bool) map[string]any {
		return map[string]any{
			"id":        id,
			"speciesId": spID,
			"nome":      all[spID].Name,
			"level":     lv,
			"slot":      nil,
			"caughtBy":  "Diego",
			"potencia":  2,
			"quality":   1.3,
			"nota":      nota,
			"shiny":     shiny,
			"ivs":       map[string]any{"hp": 25, "atk": 25, "def": 25, "spAtk": 25, "spDef": 25, "speed": 25},
		}
	}

	pks := []any{
		makePk(1, 143, 150, 4.5, false), // Snorlax tank
		makePk(2, 65, 150, 4.5, false),  // Alakazam ranged
		makePk(3, 246, 20, 4.6, false),  // Newly caught Larvitar Lv20 -> Tyranitar!
		makePk(4, 10, 15, 2.0, false),   // Weak Caterpie -> should sell to NPC
		makePk(5, 10, 15, 3.8, false),   // Redundant Caterpie with grade 3.8 -> keep for market
		makePk(6, 10, 15, 2.1, true),    // Shiny Caterpie -> protected!
		makePk(7, 150, 50, 2.5, false),  // Legendary Mewtwo -> protected!
	}

	sugg := BuildOptimalPvpTeam(pks, all, nil, "ready", 5)
	if len(sugg.TeamIDs) != 5 {
		t.Fatalf("expected 5 members in PvP team, got %d", len(sugg.TeamIDs))
	}
	// Check Snorlax (Range 1) is in front row (0..5) and Alakazam (Range 4) is in back rows (22..29)
	if h := sugg.Houses["1"]; h < 0 || h > 5 {
		t.Fatalf("expected melee tank Snorlax on front row 0..5, got house %d", h)
	}
	if h := sugg.Houses["2"]; h < 22 || h > 29 {
		t.Fatalf("expected long-range Alakazam on back row 22..29, got house %d", h)
	}

	cfg := config.DefaultAutomationConfig()
	cfg.TriageKeepReserve = 0 // core = 5 (includes Snorlax, Alakazam, Larvitar->Tyranitar, Mewtwo, Shiny Caterpie)
	cfg.TriageKeepMarket = true
	cfg.TriageMarketMinGrade = 3.5

	rep := EvaluateCatchTriage(pks, 1, "Diego", nil, nil, all, nil, cfg)
	// Larvitar (#3) must be kept for PvP due to projected Tyranitar Lv150 power
	foundLarvitarPvp := false
	for _, x := range rep.KeepPvp {
		if x.ID == 3 && x.FinalSpecies == "Tyranitar" {
			foundLarvitarPvp = true
		}
	}
	if !foundLarvitarPvp {
		t.Fatalf("expected Lv20 Larvitar (#3) to be kept in KeepPvp as Tyranitar, got KeepPvp=%+v", rep.KeepPvp)
	}
	// Weak Caterpie (#4) must be in SellNPC, while high-grade Caterpie (#5) goes to KeepMarket
	foundSell4, foundMarket5 := false, false
	for _, x := range rep.SellNPC {
		if x.ID == 4 {
			foundSell4 = true
		}
		if x.ID == 6 || x.ID == 7 || x.ID == 3 {
			t.Fatalf("protected or PvP-core pokemon #%d was placed in SellNPC!", x.ID)
		}
	}
	for _, x := range rep.KeepMarket {
		if x.ID == 5 {
			foundMarket5 = true
		}
	}
	if !foundSell4 || !foundMarket5 {
		t.Fatalf("expected #4 in SellNPC (%v) and #5 in KeepMarket (%v); report=%+v", foundSell4, foundMarket5, rep)
	}

	// With TriageKeepMarket=false, redundant #5 should move to SellNPC
	cfg.TriageKeepMarket = false
	repNoMkt := EvaluateCatchTriage(pks, 1, "Diego", nil, nil, all, nil, cfg)
	foundSell5 := false
	for _, x := range repNoMkt.SellNPC {
		if x.ID == 5 {
			foundSell5 = true
		}
	}
	if !foundSell5 {
		t.Fatalf("expected redundant #5 in SellNPC when TriageKeepMarket=false")
	}
}

func TestTeamCenterPitStopCycle(t *testing.T) {
	var sent []map[string]any
	te := NewTeamEvoManager("ACC1:Diego", "Diego", func(_ context.Context, payload any) error {
		if m, ok := payload.(map[string]any); ok {
			sent = append(sent, m)
		}
		return nil
	}, nil, nil, NewManualPauseTracker())

	opts := config.DefaultAccountOptions()
	opts.Automation.AutoTeam = true
	opts.Automation.AutoTeamMax = 2
	opts.Automation.AutoTeamVisitCenter = true

	// Step 1: Outside Center with stronger Pokémon #2 in Depot -> should send centro.ir
	estado := map[string]any{
		"level":         100,
		"activeId":      1,
		"huntSlug":      "kanto-cerulean",
		"noCentro":      false,
		"centroLivreEm": int64(0),
		"pokemons": []any{
			map[string]any{"id": 1, "nome": "Pidgey", "level": 30, "hp": 100, "poder": 500.0, "slot": 0},
			map[string]any{"id": 2, "nome": "Dragonite", "level": 80, "hp": 300, "poder": 9000.0, "slot": nil},
		},
	}
	te.Tick(context.Background(), opts, estado, nil, time.Now().UnixMilli())
	if !te.InPitStop() {
		t.Fatalf("expected pit-stop to start when stronger pokemon is in Depot")
	}
	if len(sent) != 1 || sent[0]["t"] != "centro.ir" {
		t.Fatalf("expected centro.ir, got %+v", sent)
	}

	// Step 2: Inside Center -> should move #2 into free slot 1
	estado["noCentro"] = true
	te.mu.Lock()
	te.lastTeamAt = time.Time{}
	te.mu.Unlock()
	te.Tick(context.Background(), opts, estado, nil, time.Now().UnixMilli())
	if len(sent) != 2 || sent[1]["t"] != "team.move" || asInt(sent[1]["pokemonId"]) != 2 || asInt(sent[1]["slot"]) != 1 {
		t.Fatalf("expected team.move for #2 into slot 1, got %+v", sent)
	}

	// Step 3: #2 is now in slot 1 -> should set active to #2 and return to kanto-cerulean
	asMap(asSlice(estado["pokemons"])[1])["slot"] = 1
	te.mu.Lock()
	te.lastTeamAt = time.Time{}
	te.mu.Unlock()
	te.Tick(context.Background(), opts, estado, nil, time.Now().UnixMilli())
	if te.InPitStop() {
		t.Fatalf("expected pit-stop to finish after all swaps")
	}
	foundReturn := false
	for _, m := range sent[2:] {
		if m["t"] == "hunt.select" && m["slug"] == "kanto-cerulean" {
			foundReturn = true
		}
	}
	if !foundReturn {
		t.Fatalf("expected hunt.select back to kanto-cerulean, got %+v", sent[2:])
	}
}
