package pokeidle

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"poke-mngr/internal/config"
)

// All 18 PokéIdle combat types for defensive weakness evaluation.
var allCombatTypes = []string{
	"NORMAL", "FIRE", "WATER", "GRASS", "ELECTRIC", "ICE",
	"FIGHTING", "POISON", "GROUND", "FLYING", "PSYCHIC", "BUG",
	"ROCK", "GHOST", "DRAGON", "DARK", "STEEL", "FAIRY",
}

// Standard Pokémon type chart fallback (only non-1.0 entries) when server tabelaTipos is absent.
var defaultTypeChart = map[string]map[string]float64{
	"NORMAL":   {"ROCK": 0.5, "GHOST": 0, "STEEL": 0.5},
	"FIRE":     {"FIRE": 0.5, "WATER": 0.5, "GRASS": 2, "ICE": 2, "BUG": 2, "ROCK": 0.5, "DRAGON": 0.5, "STEEL": 2},
	"WATER":    {"FIRE": 2, "WATER": 0.5, "GRASS": 0.5, "GROUND": 2, "ROCK": 2, "DRAGON": 0.5},
	"ELECTRIC": {"WATER": 2, "ELECTRIC": 0.5, "GRASS": 0.5, "GROUND": 0, "FLYING": 2, "DRAGON": 0.5},
	"GRASS":    {"FIRE": 0.5, "WATER": 2, "GRASS": 0.5, "POISON": 0.5, "GROUND": 2, "FLYING": 0.5, "BUG": 0.5, "ROCK": 2, "DRAGON": 0.5, "STEEL": 0.5},
	"ICE":      {"FIRE": 0.5, "WATER": 0.5, "GRASS": 2, "ICE": 0.5, "GROUND": 2, "FLYING": 2, "DRAGON": 2, "STEEL": 0.5},
	"FIGHTING": {"NORMAL": 2, "ICE": 2, "POISON": 0.5, "FLYING": 0.5, "PSYCHIC": 0.5, "BUG": 0.5, "ROCK": 2, "GHOST": 0, "DARK": 2, "STEEL": 2, "FAIRY": 0.5},
	"POISON":   {"GRASS": 2, "POISON": 0.5, "GROUND": 0.5, "ROCK": 0.5, "GHOST": 0.5, "STEEL": 0, "FAIRY": 2},
	"GROUND":   {"FIRE": 2, "ELECTRIC": 2, "GRASS": 0.5, "POISON": 2, "FLYING": 0, "BUG": 0.5, "ROCK": 2, "STEEL": 2},
	"FLYING":   {"ELECTRIC": 0.5, "GRASS": 2, "FIGHTING": 2, "BUG": 2, "ROCK": 0.5, "STEEL": 0.5},
	"PSYCHIC":  {"FIGHTING": 2, "POISON": 2, "PSYCHIC": 0.5, "DARK": 0, "STEEL": 0.5},
	"BUG":      {"FIRE": 0.5, "GRASS": 2, "FIGHTING": 0.5, "POISON": 0.5, "FLYING": 0.5, "PSYCHIC": 2, "GHOST": 0.5, "DARK": 2, "STEEL": 0.5, "FAIRY": 0.5},
	"ROCK":     {"FIRE": 2, "ICE": 2, "FIGHTING": 0.5, "GROUND": 0.5, "FLYING": 2, "BUG": 2, "STEEL": 0.5},
	"GHOST":    {"NORMAL": 0, "PSYCHIC": 2, "GHOST": 2, "DARK": 0.5},
	"DRAGON":   {"DRAGON": 2, "STEEL": 0.5, "FAIRY": 0},
	"DARK":     {"FIGHTING": 0.5, "PSYCHIC": 2, "GHOST": 2, "DARK": 0.5, "FAIRY": 0.5},
	"STEEL":    {"FIRE": 0.5, "WATER": 0.5, "ELECTRIC": 0.5, "ICE": 2, "ROCK": 2, "STEEL": 0.5, "FAIRY": 2},
	"FAIRY":    {"FIRE": 0.5, "FIGHTING": 2, "POISON": 0.5, "DRAGON": 2, "DARK": 2, "STEEL": 0.5},
}

// PvpSuggestedMember describes one slot in an optimized 5-Pokémon PvP lineup.
type PvpSuggestedMember struct {
	ID             int      `json:"id"`
	Name           string   `json:"name"`
	FinalSpecies   string   `json:"finalSpecies"`
	Level          int      `json:"level"`
	House          int      `json:"house"`
	Role           string   `json:"role"` // "Tank / Frente" | "Meio" | "DPS Longo Alcance"
	Range          int      `json:"range"`
	Types          []string `json:"types"`
	CurrentPower   int      `json:"currentPower"`
	ProjectedPower int      `json:"projectedPower"`
	Grade          float64  `json:"grade"`
	Shiny          bool     `json:"shiny"`
}

// PvpTeamSuggestion is returned by SuggestPvpTeam and used by AutoPvpTeam.
type PvpTeamSuggestion struct {
	TeamIDs          []int                `json:"teamIds"`
	Houses           map[string]int       `json:"houses"`
	TotalPower       int                  `json:"totalPower"`
	ProjectedPower   int                  `json:"projectedPower"`
	Members          []PvpSuggestedMember `json:"members"`
	WeaknessWarnings []string             `json:"weaknessWarnings"`
	Summary          string               `json:"summary"`
}

// CatchTriageItem explains the triage verdict for one Pokémon.
type CatchTriageItem struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	FinalSpecies   string  `json:"finalSpecies"`
	Level          int     `json:"level"`
	Grade          float64 `json:"grade"`
	ProjectedGrade float64 `json:"projectedGrade"`
	ProjectedPower int     `json:"projectedPower"`
	Action         string  `json:"action"` // "keep_pvp" | "keep_market" | "sell_npc"
	Reason         string  `json:"reason"`
}

// CatchTriageReport summarizes what SmartCatchTriage keeps for PvP, keeps for Market, or sells to NPC.
type CatchTriageReport struct {
	TotalPokemons  int               `json:"totalPokemons"`
	ProtectedCount int               `json:"protectedCount"`
	KeepPvp        []CatchTriageItem `json:"keepPvp"`
	KeepMarket     []CatchTriageItem `json:"keepMarket"`
	SellNPC        []CatchTriageItem `json:"sellNpc"`
	CutoffPower    int               `json:"cutoffPower"`
}

type evaluatedPvpCand struct {
	raw            map[string]any
	id             int
	name           string
	speciesID      int
	familyKey      string
	level          int
	shiny          bool
	currentPower   int
	projectedPower int
	grade          float64
	projectedGrade float64
	finalSpecies   string
	finalRange     int
	finalTypes     []string
	tankiness      float64
	weaknesses     map[string]float64
}

func typeEffectiveness(atk string, defTypes []string, srvTable map[string]map[string]float64) float64 {
	atk = strings.ToUpper(strings.TrimSpace(atk))
	mult := 1.0
	for _, dt := range defTypes {
		d := strings.ToUpper(strings.TrimSpace(dt))
		if d == "" {
			continue
		}
		m := 1.0
		found := false
		if srvTable != nil {
			if row := srvTable[atk]; row != nil {
				if v, ok := row[d]; ok {
					m = v
					found = true
				}
			}
		}
		if !found {
			if row := defaultTypeChart[atk]; row != nil {
				if v, ok := row[d]; ok {
					m = v
				}
			}
		}
		mult *= m
	}
	return mult
}

func computeWeaknesses(types []string, srvTable map[string]map[string]float64) map[string]float64 {
	out := map[string]float64{}
	if len(types) == 0 {
		return out
	}
	for _, atk := range allCombatTypes {
		if eff := typeEffectiveness(atk, types, srvTable); eff >= 2.0 {
			out[atk] = eff
		}
	}
	return out
}

func extractIVsInt(pk map[string]any) map[string]int {
	raw := asMap(pk["ivs"])
	out := make(map[string]int, len(statKeys))
	for _, k := range statKeys {
		out[k] = asInt(raw[k])
	}
	return out
}

func resolvePokemonQuality(pk map[string]any) float64 {
	q := asFloat(pk["quality"])
	if q == 0 {
		q = asFloat(pk["qualidade"])
	}
	if q == 0 {
		q = 1.0
	}
	return q
}

func resolvePokemonName(pk map[string]any, sp *CreatureMeta) string {
	if s := asString(pk["apelido"]); s != "" {
		return s
	}
	if s := asString(pk["nome"]); s != "" {
		return s
	}
	if sp != nil && sp.Name != "" {
		return sp.Name
	}
	return asString(pk["especie"])
}

func evaluatePvpCandidate(
	pk map[string]any,
	allCreatures map[int]CreatureMeta,
	srvTable map[string]map[string]float64,
) evaluatedPvpCand {
	id := asInt(pk["id"])
	spID := asInt(pk["speciesId"])
	lv := asInt(pk["level"])
	if lv < 1 {
		lv = 1
	}
	shiny := asBool(pk["shiny"])
	pot := asInt(pk["potencia"])
	if pot < 1 {
		pot = 1
	}
	q := resolvePokemonQuality(pk)
	ivs := extractIVsInt(pk)

	sp, hasSp := allCreatures[spID]
	var spPtr *CreatureMeta
	if hasSp {
		spCopy := sp
		spPtr = &spCopy
	}

	name := resolvePokemonName(pk, spPtr)
	curGrade := asFloat(pk["nota"])
	curPower := 0
	if spPtr != nil {
		curPower = PvpPower(pk, spPtr)
		if curGrade == 0 {
			bases := speciesBasesMap(spPtr, asMap(pk["refino"]))
			curGrade, _, _ = ComputeBirthGradeWithBases(ivs, q, pot, shiny, bases)
		}
	} else {
		curPower = int(math.Max(1, math.Round(ArenaPower(pk, 0)/1e7)))
	}

	// Project to arena reference level (max(lv, 150)) and best terminal evolution!
	projLv := lv
	if projLv < 150 {
		projLv = 150
	}
	virtualPk := deepCloneMap(pk)
	virtualPk["level"] = projLv
	// Clear cached raw stats on virtualPk so deduceBirthFactors uses exact birth factors cleanly
	if projLv != lv {
		delete(virtualPk, "stats")
	}

	projPower := curPower
	projGrade := curGrade
	finalName := name
	finalRange := 1
	var finalTypes []string
	familyKey := strings.ToLower(strings.TrimSpace(name))

	if spPtr != nil {
		finalName = spPtr.Name
		finalRange = SpeciesRange(spPtr)
		finalTypes = append([]string(nil), spPtr.Types...)
		if p150 := PvpPower(virtualPk, spPtr); p150 > projPower {
			projPower = p150
		}
		projs := FinalEvolutionProjections(virtualPk, *spPtr, allCreatures, ivs, q, pot, shiny)
		if len(projs) > 0 {
			best := projs[0]
			if best.PvpPower > projPower {
				projPower = best.PvpPower
			}
			if best.Grade > projGrade {
				projGrade = best.Grade
			}
			finalName = best.Name
			finalRange = best.Range
			if targetMeta, ok := allCreatures[best.PokeID]; ok {
				finalTypes = append([]string(nil), targetMeta.Types...)
			}
		}
		familyKey = strings.ToLower(strings.TrimSpace(finalName))
	} else {
		for _, r := range asSlice(pk["tipos"]) {
			if s := strings.ToUpper(asString(r)); s != "" {
				finalTypes = append(finalTypes, s)
			}
		}
	}

	// Tankiness metric at current/arena level for tactical board positioning
	tankiness := 0.0
	if spPtr != nil {
		st := statsAtLevel(pk, spPtr, ArenaLevel(lv))
		avgDef := float64(st["def"]+st["spDef"]) / 2.0
		tankiness = float64(CombatHP(st)) * avgDef
	} else {
		st := asMap(pk["stats"])
		avgDef := (asFloat(st["def"]) + asFloat(st["spDef"])) / 2.0
		tankiness = math.Max(24, asFloat(st["hp"])*12.0) * avgDef
	}

	return evaluatedPvpCand{
		raw:            pk,
		id:             id,
		name:           name,
		speciesID:      spID,
		familyKey:      familyKey,
		level:          lv,
		shiny:          shiny,
		currentPower:   curPower,
		projectedPower: projPower,
		grade:          curGrade,
		projectedGrade: projGrade,
		finalSpecies:   finalName,
		finalRange:     finalRange,
		finalTypes:     finalTypes,
		tankiness:      tankiness,
		weaknesses:     computeWeaknesses(finalTypes, srvTable),
	}
}

// BuildOptimalPvpTeam selects up to `teamSize` (default 5) Pokémon maximizing PvP power
// with type-weakness synergy, species diversity, and tactical 30-tile board placement.
// mode = "ready" ranks by real current PvP power; mode = "potential" ranks by projected Lv150 final-evo PvP power.
func BuildOptimalPvpTeam(
	pks []any,
	allCreatures map[int]CreatureMeta,
	srvTable map[string]map[string]float64,
	mode string,
	teamSize int,
) PvpTeamSuggestion {
	if teamSize <= 0 {
		teamSize = 5
	}
	cands := make([]evaluatedPvpCand, 0, len(pks))
	for _, raw := range pks {
		p := asMap(raw)
		if p == nil || asInt(p["id"]) <= 0 {
			continue
		}
		// Skip AoE Pokémon if we want tournament-safe, or keep for ranked? Ranked allows AoE,
		// so only skip invalid entries.
		cands = append(cands, evaluatePvpCandidate(p, allCreatures, srvTable))
	}

	scoreBase := func(c evaluatedPvpCand) float64 {
		if mode == "potential" {
			return float64(c.projectedPower)
		}
		return float64(c.currentPower)
	}

	sort.Slice(cands, func(i, j int) bool {
		si, sj := scoreBase(cands[i]), scoreBase(cands[j])
		if si != sj {
			return si > sj
		}
		return cands[i].projectedPower > cands[j].projectedPower
	})

	selected := make([]evaluatedPvpCand, 0, teamSize)
	usedIDs := map[int]bool{}
	usedFamily := map[string]bool{}
	weakCounts := map[string]int{}
	coveredTypes := map[string]bool{}
	frontCount := 0
	rangedCount := 0

	pickNext := func(allowDupFamily bool) bool {
		bestIdx := -1
		bestScore := -1.0
		for i, c := range cands {
			if usedIDs[c.id] {
				continue
			}
			if !allowDupFamily && c.familyKey != "" && usedFamily[c.familyKey] {
				continue
			}
			base := scoreBase(c)
			if base <= 0 {
				base = 1
			}
			mult := 1.0
			// Penalize stacking the same 2x+ weakness on 3+ team members
			for wt := range c.weaknesses {
				if weakCounts[wt] >= 2 {
					mult -= 0.12
				} else if weakCounts[wt] == 1 {
					mult -= 0.03
				}
			}
			// Reward type diversity
			newType := false
			for _, tp := range c.finalTypes {
				if !coveredTypes[tp] {
					newType = true
					break
				}
			}
			if newType {
				mult += 0.05
			}
			// Reward role balance (frontline tanks + ranged DPS)
			if len(selected) >= 1 {
				if c.finalRange <= 1 && frontCount < 2 {
					mult += 0.05
				} else if c.finalRange >= 2 && rangedCount < 3 {
					mult += 0.04
				}
			}
			if mult < 0.55 {
				mult = 0.55
			}
			sc := base * mult
			if sc > bestScore {
				bestScore = sc
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			return false
		}
		chosen := cands[bestIdx]
		selected = append(selected, chosen)
		usedIDs[chosen.id] = true
		if chosen.familyKey != "" {
			usedFamily[chosen.familyKey] = true
		}
		for wt := range chosen.weaknesses {
			weakCounts[wt]++
		}
		for _, tp := range chosen.finalTypes {
			coveredTypes[tp] = true
		}
		if chosen.finalRange <= 1 {
			frontCount++
		} else {
			rangedCount++
		}
		return true
	}

	for len(selected) < teamSize {
		if !pickNext(false) {
			if !pickNext(true) {
				break
			}
		}
	}

	houses, roles := AssignBoardHouses(selected)
	teamIDs := make([]int, len(selected))
	members := make([]PvpSuggestedMember, len(selected))
	totalCur := 0
	totalProj := 0
	for i, c := range selected {
		teamIDs[i] = c.id
		totalCur += c.currentPower
		totalProj += c.projectedPower
		members[i] = PvpSuggestedMember{
			ID:             c.id,
			Name:           c.name,
			FinalSpecies:   c.finalSpecies,
			Level:          c.level,
			House:          houses[strconv.Itoa(c.id)],
			Role:           roles[c.id],
			Range:          c.finalRange,
			Types:          c.finalTypes,
			CurrentPower:   c.currentPower,
			ProjectedPower: c.projectedPower,
			Grade:          math.Round(c.grade*100) / 100,
			Shiny:          c.shiny,
		}
	}

	var warnings []string
	for wt, cnt := range weakCounts {
		if cnt >= 3 {
			warnings = append(warnings, fmt.Sprintf("%d Pokémon fracos contra %s", cnt, wt))
		}
	}
	sort.Strings(warnings)

	summary := fmt.Sprintf("Time %d/5 · Poder PvP %d (Proj. Nv150: %d) · %d frente / %d alcance",
		len(selected), totalCur, totalProj, frontCount, rangedCount)
	if len(warnings) > 0 {
		summary += " · ⚠️ " + strings.Join(warnings, ", ")
	}

	return PvpTeamSuggestion{
		TeamIDs:          teamIDs,
		Houses:           houses,
		TotalPower:       totalCur,
		ProjectedPower:   totalProj,
		Members:          members,
		WeaknessWarnings: warnings,
		Summary:          summary,
	}
}

// AssignBoardHouses places selected Pokémon tactically on the 5-row, 30-tile asymmetric PvP board:
// Row 0 (0..5): front tanks / melee (Range 1), spaced apart horizontally.
// Row 1 (6..13) & Row 2 (14..21): mid-range (Range 2) & off-tanks.
// Row 3 (22..25) & Row 4 (26..29): backline long-range DPS (Range 3-4).
func AssignBoardHouses(selected []evaluatedPvpCand) (map[string]int, map[int]string) {
	houses := make(map[string]int, len(selected))
	roles := make(map[int]string, len(selected))
	if len(selected) == 0 {
		return houses, roles
	}

	frontSlots := []int{1, 4, 2, 3, 0, 5}
	midSlots := []int{8, 11, 16, 19, 7, 12, 15, 20}
	backSlots := []int{23, 24, 27, 28, 22, 25, 26, 29}

	used := map[int]bool{}
	takeFrom := func(pools ...[]int) int {
		for _, pool := range pools {
			for _, tile := range pool {
				if !used[tile] {
					used[tile] = true
					return tile
				}
			}
		}
		for i := 0; i < 30; i++ {
			if !used[i] {
				used[i] = true
				return i
			}
		}
		return 0
	}

	// Sort by range ASC, then tankiness DESC so tankiest melee grabs center-front first
	ordered := append([]evaluatedPvpCand(nil), selected...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].finalRange != ordered[j].finalRange {
			return ordered[i].finalRange < ordered[j].finalRange
		}
		return ordered[i].tankiness > ordered[j].tankiness
	})

	for idx, c := range ordered {
		var tile int
		var role string
		if c.finalRange <= 1 || (idx == 0 && len(ordered) >= 3) {
			tile = takeFrom(frontSlots, midSlots, backSlots)
			role = "Tank / Frente"
		} else if c.finalRange == 2 {
			tile = takeFrom(midSlots, backSlots, frontSlots)
			role = "Meio"
		} else {
			tile = takeFrom(backSlots, midSlots, frontSlots)
			role = "DPS Longo Alcance"
		}
		houses[strconv.Itoa(c.id)] = tile
		roles[c.id] = role
	}
	return houses, roles
}

// EvaluateCatchTriage classifies every captured Pokémon in Depot:
// 1. Upgrades / fits into Top (5 + reserve) PvP potential core -> KEEP_PVP
// 2. Redundant for PvP, but high grade (current or final-evo >= TriageMarketMinGrade) and TriageKeepMarket -> KEEP_MARKET
// 3. Weak / redundant and passes every safety invariant -> SELL_NPC
func EvaluateCatchTriage(
	pks []any,
	activeID int,
	nick string,
	locked map[int]bool,
	savedPvpIDs []int,
	allCreatures map[int]CreatureMeta,
	srvTable map[string]map[string]float64,
	cfg config.AutomationConfig,
) CatchTriageReport {
	cfg.Normalize()
	report := CatchTriageReport{
		TotalPokemons: len(pks),
		KeepPvp:       []CatchTriageItem{},
		KeepMarket:    []CatchTriageItem{},
		SellNPC:       []CatchTriageItem{},
	}
	if len(pks) == 0 || len(allCreatures) == 0 {
		return report
	}

	coreSize := 5 + cfg.TriageKeepReserve
	if coreSize < 5 {
		coreSize = 5
	}
	idealCore := BuildOptimalPvpTeam(pks, allCreatures, srvTable, "potential", coreSize)
	keepPvpIDs := make(map[int]bool, len(idealCore.TeamIDs))
	cutoff := 0
	for _, m := range idealCore.Members {
		keepPvpIDs[m.ID] = true
		if cutoff == 0 || m.ProjectedPower < cutoff {
			cutoff = m.ProjectedPower
		}
		report.KeepPvp = append(report.KeepPvp, CatchTriageItem{
			ID:             m.ID,
			Name:           m.Name,
			FinalSpecies:   m.FinalSpecies,
			Level:          m.Level,
			Grade:          m.Grade,
			ProjectedGrade: m.Grade,
			ProjectedPower: m.ProjectedPower,
			Action:         "keep_pvp",
			Reason:         fmt.Sprintf("Top %d PvP (%s · Proj. Nv150: %d)", coreSize, m.Role, m.ProjectedPower),
		})
	}
	report.CutoffPower = cutoff

	savedPvpSet := make(map[int]bool, len(savedPvpIDs))
	for _, id := range savedPvpIDs {
		savedPvpSet[id] = true
	}

	var sellable []CatchTriageItem
	for _, raw := range pks {
		p := asMap(raw)
		if p == nil {
			continue
		}
		id := asInt(p["id"])
		if id <= 0 {
			continue
		}
		if keepPvpIDs[id] {
			continue
		}

		// Absolute protections: active, in team, in saved PvP team, locked, not caught by me,
		// starter, shiny, legendary/mythic/epic, mega, P4+, level>=80, held item, skin, casa, TM, refino.
		if isProtectedFromTriageSale(p, activeID, nick, locked, savedPvpSet, allCreatures) {
			report.ProtectedCount++
			continue
		}

		ev := evaluatePvpCandidate(p, allCreatures, srvTable)
		bestGrade := ev.grade
		if ev.projectedGrade > bestGrade {
			bestGrade = ev.projectedGrade
		}

		if cfg.TriageKeepMarket && bestGrade >= cfg.TriageMarketMinGrade {
			report.KeepMarket = append(report.KeepMarket, CatchTriageItem{
				ID:             id,
				Name:           ev.name,
				FinalSpecies:   ev.finalSpecies,
				Level:          ev.level,
				Grade:          math.Round(ev.grade*100) / 100,
				ProjectedGrade: math.Round(ev.projectedGrade*100) / 100,
				ProjectedPower: ev.projectedPower,
				Action:         "keep_market",
				Reason:         fmt.Sprintf("Já há melhores no time (corte %d), mas nota %.2f serve p/ Mercado/Auto-Venda", cutoff, bestGrade),
			})
			continue
		}

		sellable = append(sellable, CatchTriageItem{
			ID:             id,
			Name:           ev.name,
			FinalSpecies:   ev.finalSpecies,
			Level:          ev.level,
			Grade:          math.Round(ev.grade*100) / 100,
			ProjectedGrade: math.Round(ev.projectedGrade*100) / 100,
			ProjectedPower: ev.projectedPower,
			Action:         "sell_npc",
			Reason:         fmt.Sprintf("Abaixo do corte PvP (%d < %d) e nota %.2f", ev.projectedPower, cutoff, bestGrade),
		})
	}

	// Never drop below 2 Pokémon total on the account
	maxSell := len(pks) - 2
	if maxSell < 0 {
		maxSell = 0
	}
	if len(sellable) > maxSell {
		sellable = sellable[:maxSell]
	}
	report.SellNPC = sellable
	return report
}

func isProtectedFromTriageSale(
	pk map[string]any,
	activeID int,
	nick string,
	locked map[int]bool,
	savedPvpSet map[int]bool,
	allCreatures map[int]CreatureMeta,
) bool {
	id := asInt(pk["id"])
	if id <= 0 || id == activeID || pk["slot"] != nil || locked[id] || savedPvpSet[id] {
		return true
	}
	if !isCaughtByMe(pk, nick) {
		return true
	}
	if asBool(pk["starter"]) || asBool(pk["shiny"]) || asBool(pk["legendary"]) || asBool(pk["lendario"]) || asBool(pk["mega"]) {
		return true
	}
	spID := asInt(pk["speciesId"])
	if spID <= 0 || spID >= 9000 {
		return true
	}
	if asInt(pk["heldItemId"]) > 0 || asString(pk["skin"]) != "" || pk["casa"] != nil {
		return true
	}
	if pk["tmElemental"] != nil && asString(pk["tmElemental"]) != "" {
		return true
	}
	if asBool(pk["tmAoe"]) || asBool(pk["aoe"]) || asInt(pk["refinoTotal"]) > 0 {
		return true
	}
	if asInt(pk["potencia"]) >= 4 || asInt(pk["level"]) >= 80 {
		return true
	}
	cm, ok := allCreatures[spID]
	if !ok || protectedRarities[strings.ToUpper(cm.Rarity)] {
		return true
	}
	return false
}
