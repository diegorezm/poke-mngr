package pokeidle

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"poke-mngr/internal/config"
)

type branchedEvoOption struct {
	TargetID int
	Level    int
}

var (
	forcedStoneTypeBySpecies = map[int]string{
		16: "FLYING", 17: "FLYING", 21: "FLYING", 163: "FLYING",
		276: "FLYING", 13276: "FLYING", 333: "FLYING", 13333: "FLYING",
		396: "FLYING", 397: "FLYING", 627: "FLYING", 661: "FLYING",
		731: "FLYING", 732: "FLYING",
	}

	stoneNameByType = map[string]string{
		"NORMAL":   "Sun Stone",
		"FIRE":     "Fire Stone",
		"WATER":    "Water Stone",
		"GRASS":    "Leaf Stone",
		"ELECTRIC": "Thunder Stone",
		"ICE":      "Ice Stone",
		"FIGHTING": "Punch Stone",
		"POISON":   "Venom Stone",
		"GROUND":   "Earth Stone",
		"FLYING":   "Feather Stone",
		"PSYCHIC":  "Enigma Stone",
		"BUG":      "Cocoon Stone",
		"ROCK":     "Rock Stone",
		"GHOST":    "Darkness Stone",
		"DRAGON":   "Ancient Stone",
		"DARK":     "Darkness Stone",
		"STEEL":    "Metal Stone",
		"FAIRY":    "Heart Stone",
	}

	branchedEvolutions = map[int][]branchedEvoOption{
		25:    {{26, 80}, {4026, 43100}},
		44:    {{45, 70}, {182, 50}},
		61:    {{62, 80}, {186, 70}},
		79:    {{80, 60}, {199, 1000}},
		102:   {{103, 100}, {4103, 34650}},
		104:   {{105, 50}, {4105, 34650}},
		109:   {{110, 60}, {5110, 69300}},
		123:   {{212, 80}, {900, 27500}},
		133:   {{134, 80}, {135, 80}, {136, 80}, {196, 80}, {197, 80}, {470, 80}, {471, 80}, {700, 80}},
		156:   {{157, 80}, {6157, 86150}},
		217:   {{901, 46150}, {8901, 160300}},
		236:   {{237, 60}, {106, 60}, {107, 60}},
		265:   {{266, 650}, {268, 500}},
		281:   {{282, 100}, {475, 1500}},
		290:   {{291, 700}, {292, 500}},
		361:   {{362, 80}, {478, 1250}},
		366:   {{367, 700}, {368, 550}},
		412:   {{413, 2000}, {414, 1250}, {8413, 2000}, {9413, 2000}},
		439:   {{122, 80}, {5122, 64000}},
		502:   {{503, 100}, {6503, 86150}},
		548:   {{549, 100}, {6549, 69300}},
		550:   {{902, 69300}, {8902, 69300}},
		627:   {{628, 100}, {6628, 69300}},
		646:   {{8646, 8600}, {9646, 8600}},
		680:   {{681, 16000}, {8681, 21200}},
		704:   {{705, 40}, {6705, 64000}},
		712:   {{713, 100}, {6713, 69300}},
		723:   {{724, 100}, {6724, 86150}},
		744:   {{745, 34650}, {8745, 34650}, {9745, 34650}},
		790:   {{791, 7500}, {792, 7500}},
		800:   {{8800, 35150}, {9800, 35150}},
		840:   {{841, 30450}, {842, 26150}, {1011, 40000}},
		898:   {{8898, 64950}, {9898, 64950}},
		935:   {{936, 120550}, {937, 120550}},
		1017:  {{9017, 160300}, {8017, 160300}, {12017, 160300}},
		5079:  {{5080, 69300}, {5199, 69300}},
		13265: {{266, 650}, {268, 500}},
		13281: {{282, 100}, {475, 1500}},
		13290: {{291, 700}, {292, 500}},
		13361: {{362, 80}, {478, 1250}},
		13366: {{367, 700}, {368, 550}},
	}
)

type stoneQuotePending struct {
	Seq     int64
	ItemID  int
	Name    string
	AskedAt time.Time
}

type teamPitStop struct {
	ReturnSlug string
	StartedAt  time.Time
	Phase      string // "going" | "swapping"
	LastStepAt time.Time
}

type TeamEvoManager struct {
	mu          sync.Mutex
	accName     string
	nick        string
	sendFn      func(context.Context, any) error
	creatures   *CreatureCatalog
	catalog     *ItemCatalog
	manualPause *ManualPauseTracker

	connectedAt   time.Time
	lastTeamAt    time.Time
	lastEvoAt     time.Time
	lastTriageAt  time.Time
	lastPvpSave   time.Time
	lastPitStopAt time.Time
	pitStop       *teamPitStop
	forcePitStop  bool
	triedEvo      map[string]bool
	soldRecently  map[int]time.Time
	pendingQuote  *stoneQuotePending
}

func NewTeamEvoManager(
	accName, nick string,
	sendFn func(context.Context, any) error,
	creatures *CreatureCatalog,
	catalog *ItemCatalog,
	manualPause *ManualPauseTracker,
) *TeamEvoManager {
	return &TeamEvoManager{
		accName:      accName,
		nick:         nick,
		sendFn:       sendFn,
		creatures:    creatures,
		catalog:      catalog,
		manualPause:  manualPause,
		triedEvo:     map[string]bool{},
		soldRecently: map[int]time.Time{},
	}
}

func (te *TeamEvoManager) OnWelcome() {
	te.mu.Lock()
	te.connectedAt = time.Now()
	te.pitStop = nil
	te.forcePitStop = false
	te.mu.Unlock()
}

// InPitStop reports whether TeamEvoManager is currently visiting the Pokémon Center to swap party slots.
func (te *TeamEvoManager) InPitStop() bool {
	te.mu.Lock()
	defer te.mu.Unlock()
	return te.pitStop != nil
}

// TriggerTeamSync schedules an immediate Center pit-stop on the next tick (bypassing the 10m cooldown once).
func (te *TeamEvoManager) TriggerTeamSync() {
	te.mu.Lock()
	te.forcePitStop = true
	te.lastTeamAt = time.Time{}
	te.mu.Unlock()
}

// Tick runs Auto-Team / TrainPvpTeam, Auto-Evolve, SmartCatchTriage, and AutoPvpTeam.
func (te *TeamEvoManager) Tick(
	ctx context.Context,
	opts config.AccountOptions,
	estado map[string]any,
	typeTable map[string]map[string]float64,
	srvNowMs int64,
) {
	if estado == nil {
		return
	}
	cfg := opts.Automation
	cfg.Normalize()
	now := time.Now()

	teamPaused := te.manualPause != nil && te.manualPause.IsTeamPaused()
	if !teamPaused {
		if cfg.AutoTeam || cfg.TrainPvpTeam || te.InPitStop() || te.hasForcedSync() {
			te.tickTeam(ctx, now, cfg, estado, typeTable, srvNowMs)
		}
		if cfg.AutoEvolve && !te.InPitStop() {
			te.tickEvolve(ctx, now, cfg, estado)
		}
		if cfg.AutoPvpTeam && !te.InPitStop() {
			te.tickAutoPvpTeam(ctx, now, estado, typeTable)
		}
	}
	if cfg.SmartCatchTriage && !te.InPitStop() {
		te.tickSmartCatchTriage(ctx, now, cfg, estado, typeTable)
	}
}

func (te *TeamEvoManager) hasForcedSync() bool {
	te.mu.Lock()
	defer te.mu.Unlock()
	return te.forcePitStop
}

func (te *TeamEvoManager) tickTeam(
	ctx context.Context,
	now time.Time,
	cfg config.AutomationConfig,
	estado map[string]any,
	typeTable map[string]map[string]float64,
	srvNowMs int64,
) {
	te.mu.Lock()
	ps := te.pitStop
	forced := te.forcePitStop
	minGap := 12 * time.Second
	if ps != nil {
		minGap = 2 * time.Second
	}
	if !forced && now.Sub(te.lastTeamAt) < minGap {
		te.mu.Unlock()
		return
	}
	te.mu.Unlock()

	trainerLv := asInt(estado["level"])
	activeID := asInt(estado["activeId"])
	maxSlots := cfg.AutoTeamMax
	if maxSlots < 1 {
		maxSlots = 1
	}
	if maxSlots > 5 {
		maxSlots = 5
	}

	type pkEntry struct {
		raw    map[string]any
		id     int
		slot   *int
		hp     int
		level  int
		power  float64
		usable bool
	}

	rawPks := asSlice(estado["pokemons"])
	var all []pkEntry
	byID := map[int]pkEntry{}
	var activeEntry *pkEntry
	for _, raw := range rawPks {
		p := asMap(raw)
		if p == nil {
			continue
		}
		id := asInt(p["id"])
		if id <= 0 {
			continue
		}
		var slotPtr *int
		if p["slot"] != nil {
			s := asInt(p["slot"])
			slotPtr = &s
		}
		lv := asInt(p["level"])
		usable := !asBool(p["shiny"]) && (asBool(p["starter"]) || lv <= trainerLv+5)
		e := pkEntry{
			raw:    p,
			id:     id,
			slot:   slotPtr,
			hp:     asInt(p["hp"]),
			level:  lv,
			power:  asFloat(p["poder"]),
			usable: usable,
		}
		all = append(all, e)
		byID[id] = e
		if id == activeID {
			cp := e
			activeEntry = &cp
		}
	}

	var desired []pkEntry
	var preferActiveID int

	// If TrainPvpTeam is enabled, prioritize ideal PvP core members that still need levels (< TrainPvpTargetLv)
	if cfg.TrainPvpTeam && te.creatures != nil && te.creatures.Loaded() {
		ideal := BuildOptimalPvpTeam(rawPks, te.creatures.All(), typeTable, "potential", maxSlots)
		for _, id := range ideal.TeamIDs {
			if e, ok := byID[id]; ok && e.usable {
				desired = append(desired, e)
				if preferActiveID == 0 && e.slot != nil && e.hp > 0 && e.level < cfg.TrainPvpTargetLv {
					preferActiveID = e.id
				}
			}
		}
	}

	if len(desired) == 0 {
		var usable []pkEntry
		for _, e := range all {
			if e.usable {
				usable = append(usable, e)
			}
		}
		if len(usable) == 0 {
			return
		}
		sort.Slice(usable, func(i, j int) bool { return usable[i].power > usable[j].power })
		desired = usable
		if len(desired) > maxSlots {
			desired = desired[:maxSlots]
		}
	}

	desiredSet := make(map[int]bool, len(desired))
	for _, d := range desired {
		desiredSet[d.id] = true
	}

	// Check whether any desired Pokémon is still sitting in Depot (slot == nil)
	needsDepotSwap := false
	for _, d := range desired {
		if d.slot == nil {
			needsDepotSwap = true
			break
		}
	}

	// 1. Switch active (works anywhere, unless currently walking to Center for a pit-stop)
	if ps == nil {
		if preferActiveID > 0 && activeEntry != nil && preferActiveID != activeEntry.id && activeEntry.hp > 0 {
			target := byID[preferActiveID]
			te.mu.Lock()
			te.lastTeamAt = now
			te.mu.Unlock()
			log.Printf("[%s] treino PvP: ativo → %s Nv%d (meta Nv%d)", te.accName, asString(target.raw["nome"]), target.level, cfg.TrainPvpTargetLv)
			_ = te.sendFn(ctx, map[string]any{"t": "team.active", "pokemonId": target.id})
			return
		}

		for _, d := range desired {
			if d.slot != nil && d.hp > 0 {
				if activeEntry != nil && d.id != activeEntry.id && activeEntry.hp > 0 && d.power > activeEntry.power {
					te.mu.Lock()
					te.lastTeamAt = now
					te.mu.Unlock()
					log.Printf("[%s] equipe: ativo → %s Nv%d (poder %.0f)", te.accName, asString(d.raw["nome"]), d.level, d.power)
					_ = te.sendFn(ctx, map[string]any{"t": "team.active", "pokemonId": d.id})
					return
				}
				break
			}
		}
	}

	// 2. Manage automatic Center pit-stop if desired Pokémon are in Depot
	inCenter := asBool(estado["noCentro"])
	boss := asMap(estado["boss"])
	inBoss := boss["arena"] != nil || asBool(boss["auto"])
	huntPaused := te.manualPause != nil && te.manualPause.IsHuntPaused()

	if ps == nil && needsDepotSwap && !inCenter && !inBoss && !huntPaused && (cfg.AutoTeamVisitCenter || forced) {
		te.mu.Lock()
		cooldownOK := forced || te.lastPitStopAt.IsZero() || now.Sub(te.lastPitStopAt) >= 10*time.Minute
		if cooldownOK {
			te.forcePitStop = false
			te.pitStop = &teamPitStop{
				ReturnSlug: asString(estado["huntSlug"]),
				StartedAt:  now,
				Phase:      "going",
			}
			ps = te.pitStop
		}
		te.mu.Unlock()
		if ps != nil {
			log.Printf("[%s] equipe: upgrade no Depot detectado → indo ao Centro para atualizar equipe (retorno: %s)", te.accName, ps.ReturnSlug)
		}
	} else if forced && !needsDepotSwap {
		te.mu.Lock()
		te.forcePitStop = false
		te.mu.Unlock()
	}

	if ps != nil {
		// Safety timeouts so we can never get stuck in Center or waiting forever
		if !inCenter && now.Sub(ps.StartedAt) > 90*time.Second {
			log.Printf("[%s] equipe: pit-stop expirou aguardando entrar no Centro (90s); cancelando", te.accName)
			te.mu.Lock()
			te.pitStop = nil
			te.lastPitStopAt = now
			te.mu.Unlock()
			return
		}
		if inCenter && now.Sub(ps.StartedAt) > 75*time.Second {
			ret := ps.ReturnSlug
			log.Printf("[%s] equipe: pit-stop atingiu limite de tempo; voltando para a hunt %s", te.accName, ret)
			te.mu.Lock()
			te.pitStop = nil
			te.lastPitStopAt = now
			te.mu.Unlock()
			if ret != "" {
				_ = te.sendFn(ctx, map[string]any{"t": "hunt.select", "slug": ret})
			}
			return
		}

		if !inCenter {
			lockUntil := asInt64(estado["centroLivreEm"])
			if lockUntil > 0 && srvNowMs > 0 && srvNowMs < lockUntil {
				return // wait until combat lock clears
			}
			te.mu.Lock()
			canSend := now.Sub(ps.LastStepAt) >= 3*time.Second
			if canSend {
				ps.LastStepAt = now
				te.lastTeamAt = now
			}
			te.mu.Unlock()
			if canSend {
				_ = te.sendFn(ctx, map[string]any{"t": "centro.ir"})
			}
			return
		}

		// We are inside the Center!
		if ps.Phase == "going" {
			te.mu.Lock()
			ps.Phase = "swapping"
			te.mu.Unlock()
		}
	}

	// 3. Team/Depot moves only work inside Pokémon Center
	if !inCenter {
		return
	}

	occupied := map[int]bool{}
	var inTeam []pkEntry
	for _, e := range all {
		if e.slot != nil {
			occupied[*e.slot] = true
			inTeam = append(inTeam, e)
		}
	}

	freeSlot := -1
	for s := 0; s < maxSlots; s++ {
		if !occupied[s] {
			freeSlot = s
			break
		}
	}

	for _, d := range desired {
		if d.slot == nil {
			if freeSlot >= 0 {
				te.mu.Lock()
				te.lastTeamAt = now
				te.mu.Unlock()
				log.Printf("[%s] equipe: colocando %s no slot %d", te.accName, asString(d.raw["nome"]), freeSlot)
				_ = te.sendFn(ctx, map[string]any{"t": "team.move", "pokemonId": d.id, "slot": freeSlot})
				return
			}
			// Team full: remove weakest undesired non-active member
			var weakest *pkEntry
			for i := range inTeam {
				m := &inTeam[i]
				if desiredSet[m.id] || m.id == activeID {
					continue
				}
				if weakest == nil || m.power < weakest.power {
					weakest = m
				}
			}
			if weakest != nil {
				te.mu.Lock()
				te.lastTeamAt = now
				te.mu.Unlock()
				log.Printf("[%s] equipe: removendo %s para abrir vaga", te.accName, asString(weakest.raw["nome"]))
				_ = te.sendFn(ctx, map[string]any{"t": "team.move", "pokemonId": weakest.id, "slot": nil})
				return
			}
			// Edge case: only the current active Pokémon is undesired and team is full -> switch active first so next tick removes it!
			for _, m := range inTeam {
				if desiredSet[m.id] && m.id != activeID && m.hp > 0 {
					te.mu.Lock()
					te.lastTeamAt = now
					te.mu.Unlock()
					log.Printf("[%s] equipe: trocando ativo para %s para liberar o ativo antigo", te.accName, asString(m.raw["nome"]))
					_ = te.sendFn(ctx, map[string]any{"t": "team.active", "pokemonId": m.id})
					return
				}
			}
			break
		}
	}

	// All desired swaps finished while in pit-stop -> set best active & return to hunt!
	if ps != nil {
		if preferActiveID > 0 && activeEntry != nil && preferActiveID != activeEntry.id {
			_ = te.sendFn(ctx, map[string]any{"t": "team.active", "pokemonId": preferActiveID})
		} else if len(desired) > 0 && desired[0].slot != nil && activeEntry != nil && desired[0].id != activeEntry.id {
			_ = te.sendFn(ctx, map[string]any{"t": "team.active", "pokemonId": desired[0].id})
		}
		ret := ps.ReturnSlug
		te.mu.Lock()
		te.pitStop = nil
		te.lastPitStopAt = now
		te.mu.Unlock()
		log.Printf("[%s] equipe: troca concluída no Centro! Voltando para %s", te.accName, ret)
		if ret != "" {
			_ = te.sendFn(ctx, map[string]any{"t": "hunt.select", "slug": ret})
		}
	}
}

func (te *TeamEvoManager) tickEvolve(ctx context.Context, now time.Time, cfg config.AutomationConfig, estado map[string]any) {
	if te.creatures == nil || !te.creatures.Loaded() || te.catalog == nil {
		return
	}
	te.mu.Lock()
	if now.Sub(te.lastEvoAt) < 30*time.Second {
		te.mu.Unlock()
		return
	}
	if te.pendingQuote != nil && now.Sub(te.pendingQuote.AskedAt) > 30*time.Second {
		te.pendingQuote = nil
	}
	hasQuote := te.pendingQuote != nil
	te.mu.Unlock()

	items := asMap(estado["items"])
	var team []map[string]any
	for _, raw := range asSlice(estado["pokemons"]) {
		p := asMap(raw)
		if p != nil && p["slot"] != nil && !asBool(p["shiny"]) {
			team = append(team, p)
		}
	}
	sort.Slice(team, func(i, j int) bool { return asFloat(team[i]["poder"]) > asFloat(team[j]["poder"]) })

	for _, p := range team {
		spID := asInt(p["speciesId"])
		pkLv := asInt(p["level"])
		cm, ok := te.creatures.Get(spID)
		if !ok {
			continue
		}

		targetID := 0
		stoneType := ""

		if opts, isBranched := branchedEvolutions[spID]; isBranched {
			type cand struct {
				targetID int
				typ      string
				stoneID  int
				hasStone bool
				bst      int
			}
			var cands []cand
			for _, bo := range opts {
				minLv := bo.Level
				if cfg.EvolveMinLevel > minLv {
					minLv = cfg.EvolveMinLevel
				}
				if pkLv < minLv {
					continue
				}
				dst, ok := te.creatures.Get(bo.TargetID)
				if !ok {
					continue
				}
				tp := forcedStoneTypeBySpecies[spID]
				if tp == "" && len(dst.Types) > 0 {
					tp = dst.Types[0]
				}
				if tp == "" && len(cm.Types) > 0 {
					tp = cm.Types[0]
				}
				sName := stoneNameByType[strings.ToUpper(tp)]
				sID := te.catalog.IDByName(sName)
				if sID <= 0 {
					continue
				}
				cands = append(cands, cand{
					targetID: bo.TargetID,
					typ:      tp,
					stoneID:  sID,
					hasStone: mapIntValue(items, sID) > 0,
					bst:      dst.BST(),
				})
			}
			if len(cands) == 0 {
				continue
			}
			sort.Slice(cands, func(i, j int) bool {
				if cands[i].hasStone != cands[j].hasStone {
					return cands[i].hasStone
				}
				return cands[i].bst > cands[j].bst
			})
			targetID = cands[0].targetID
			stoneType = cands[0].typ
		} else {
			if cm.EvolvesToID <= 0 {
				continue
			}
			minLv := cm.EvolveLevel
			if cfg.EvolveMinLevel > minLv {
				minLv = cfg.EvolveMinLevel
			}
			if pkLv < minLv {
				continue
			}
			targetID = cm.EvolvesToID
			stoneType = forcedStoneTypeBySpecies[spID]
			if stoneType == "" && len(cm.Types) > 0 {
				stoneType = cm.Types[0]
			}
		}

		stoneName := stoneNameByType[strings.ToUpper(stoneType)]
		stoneID := te.catalog.IDByName(stoneName)
		if targetID <= 0 || stoneID <= 0 {
			continue
		}

		pkID := asInt(p["id"])
		tryKey := fmt.Sprintf("%d:%d", pkID, pkLv/5)
		te.mu.Lock()
		already := te.triedEvo[tryKey]
		te.mu.Unlock()
		if already {
			continue
		}

		if mapIntValue(items, stoneID) > 0 {
			te.mu.Lock()
			te.triedEvo[tryKey] = true
			te.lastEvoAt = now
			te.mu.Unlock()
			dstName := fmt.Sprintf("#%d", targetID)
			if dst, ok := te.creatures.Get(targetID); ok && dst.Name != "" {
				dstName = dst.Name
			}
			log.Printf("[%s] evolução: %s Nv%d → %s com %s", te.accName, asString(p["nome"]), pkLv, dstName, stoneName)
			_ = te.sendFn(ctx, map[string]any{
				"t":         "pokemon.evoluir",
				"pokemonId": pkID,
				"alvoId":    targetID,
			})
			return
		}

		if !hasQuote {
			seq := now.UnixMilli() % 1_000_000_000
			te.mu.Lock()
			te.lastEvoAt = now
			te.pendingQuote = &stoneQuotePending{
				Seq:     seq,
				ItemID:  stoneID,
				Name:    stoneName,
				AskedAt: now,
			}
			te.mu.Unlock()
			log.Printf("[%s] evolução: cotando %s (ouro) no Mercado para %s", te.accName, stoneName, asString(p["nome"]))
			_ = te.sendFn(ctx, map[string]any{
				"t":      "market.cotarLote",
				"tipo":   "item",
				"itemId": stoneID,
				"moeda":  "gold",
				"qtd":    1,
				"seq":    seq,
			})
			return
		}
		return
	}
}

// HandleMarketQuote processes `market` frames with aba == "cotarLote" for stone auto-purchase.
func (te *TeamEvoManager) HandleMarketQuote(ctx context.Context, msg map[string]any, estado map[string]any, cfg config.AutomationConfig) {
	if asString(msg["aba"]) != "cotarLote" {
		return
	}
	seq := asInt64(msg["seq"])
	te.mu.Lock()
	pq := te.pendingQuote
	if pq == nil || pq.Seq != seq {
		te.mu.Unlock()
		return
	}
	te.pendingQuote = nil
	te.mu.Unlock()

	cfg.Normalize()
	total := asInt64(msg["total"])
	if !asBool(msg["disponivel"]) || total <= 0 {
		log.Printf("[%s] evolução: %s sem anúncio em ouro no momento", te.accName, pq.Name)
		return
	}
	gold := asInt64(estado["gold"])
	maxByFrac := int64(float64(gold) * cfg.EvolveStoneMaxFrac)
	if total > cfg.EvolveStoneMaxGold || total > maxByFrac {
		log.Printf("[%s] evolução: %s custa %d ouro (acima do teto %d ou %.0f%% do ouro)", te.accName, pq.Name, total, cfg.EvolveStoneMaxGold, cfg.EvolveStoneMaxFrac*100)
		return
	}
	precoMax := asInt64(msg["precoMax"])
	if precoMax <= 0 {
		precoMax = total
	}
	log.Printf("[%s] evolução: comprando 1× %s por %d ouro no Mercado", te.accName, pq.Name, total)
	_ = te.sendFn(ctx, map[string]any{
		"t":        "market.comprarLote",
		"tipo":     "item",
		"itemId":   pq.ItemID,
		"moeda":    "gold",
		"qtd":      1,
		"precoMax": precoMax,
		"totalMax": total,
	})
}

func (te *TeamEvoManager) tickSmartCatchTriage(
	ctx context.Context,
	now time.Time,
	cfg config.AutomationConfig,
	estado map[string]any,
	typeTable map[string]map[string]float64,
) {
	if te.creatures == nil || !te.creatures.Loaded() {
		return
	}
	te.mu.Lock()
	if (!te.connectedAt.IsZero() && now.Sub(te.connectedAt) < 15*time.Second) || now.Sub(te.lastTriageAt) < 20*time.Second {
		te.mu.Unlock()
		return
	}
	te.lastTriageAt = now
	for id, at := range te.soldRecently {
		if now.Sub(at) > 2*time.Minute {
			delete(te.soldRecently, id)
		}
	}
	te.mu.Unlock()

	auto := asMap(estado["automation"])
	if asBool(auto["autoVendaDepot"]) {
		return // wait until native autoVendaDepot is disabled by RoutineManager
	}
	boss := asMap(estado["boss"])
	if boss["arena"] != nil || asBool(boss["auto"]) {
		return
	}

	locked := map[int]bool{}
	for _, id := range asIntSlice(auto["pokemonTravado"]) {
		locked[id] = true
	}
	savedPvp := asIntSlice(estado["pvpTime"])
	allCreatures := te.creatures.All()
	report := EvaluateCatchTriage(
		asSlice(estado["pokemons"]),
		asInt(estado["activeId"]),
		te.nick,
		locked,
		savedPvp,
		allCreatures,
		typeTable,
		cfg,
	)
	if len(report.SellNPC) == 0 {
		return
	}

	sent := 0
	for _, item := range report.SellNPC {
		if sent >= 20 {
			break
		}
		te.mu.Lock()
		_, recent := te.soldRecently[item.ID]
		if !recent {
			te.soldRecently[item.ID] = now
		}
		te.mu.Unlock()
		if recent {
			continue
		}
		_ = te.sendFn(ctx, map[string]any{"t": "shop.sellPokemon", "pokemonId": item.ID})
		sent++
	}
	if sent > 0 {
		log.Printf("[%s] triagem PvP: vendendo %d captura(s) fraca(s) ao NPC (corte PvP=%d, guardados p/ Mercado=%d)",
			te.accName, sent, report.CutoffPower, len(report.KeepMarket))
	}
}

func (te *TeamEvoManager) tickAutoPvpTeam(
	ctx context.Context,
	now time.Time,
	estado map[string]any,
	typeTable map[string]map[string]float64,
) {
	if te.creatures == nil || !te.creatures.Loaded() {
		return
	}
	if asInt(estado["level"]) < pvpLevelMin {
		return
	}
	te.mu.Lock()
	if !te.lastPvpSave.IsZero() && now.Sub(te.lastPvpSave) < time.Hour {
		te.mu.Unlock()
		return
	}
	te.mu.Unlock()

	rawPks := asSlice(estado["pokemons"])
	if len(rawPks) == 0 {
		return
	}
	allCreatures := te.creatures.All()
	sugg := BuildOptimalPvpTeam(rawPks, allCreatures, typeTable, "ready", pvpTeamMax)
	if len(sugg.TeamIDs) == 0 {
		return
	}

	// Compare against currently saved PvP team power
	curIDs := asIntSlice(estado["pvpTime"])
	byID := make(map[int]map[string]any, len(rawPks))
	for _, r := range rawPks {
		if m := asMap(r); m != nil {
			byID[asInt(m["id"])] = m
		}
	}
	curPower := 0
	validCur := 0
	for _, id := range curIDs {
		if pk := byID[id]; pk != nil {
			validCur++
			if sp, ok := allCreatures[asInt(pk["speciesId"])]; ok {
				spCopy := sp
				curPower += PvpPower(pk, &spCopy)
			}
		}
	}

	needSave := validCur < len(sugg.TeamIDs) || (curPower > 0 && float64(sugg.TotalPower) >= float64(curPower)*1.05) || (curPower == 0 && sugg.TotalPower > 0)
	if !needSave {
		return
	}

	te.mu.Lock()
	te.lastPvpSave = now
	te.mu.Unlock()

	log.Printf("[%s] auto-time PvP: salvando equipe tática (%s)", te.accName, sugg.Summary)
	_ = te.sendFn(ctx, map[string]any{
		"t":          "pvp.time.salvar",
		"pokemonIds": sugg.TeamIDs,
		"casas":      sugg.Houses,
	})
}
