package pokeidle

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// OrbPokemonFee computes the exact progressive Orb market fee for Pokémon sales:
// 13% up to 500 Orbs, 10% from 501..5000 Orbs, 7.5% above 5000 Orbs.
func OrbPokemonFee(total int64) int64 {
	if total <= 0 {
		return 0
	}
	brackets := []struct {
		upTo int64
		bp   int64
	}{
		{500, 1300},
		{5000, 1000},
		{math.MaxInt64, 750},
	}
	var floor int64
	var bpSum int64
	for _, b := range brackets {
		capVal := total
		if capVal > b.upTo {
			capVal = b.upTo
		}
		if capVal <= floor {
			break
		}
		bpSum += (capVal - floor) * b.bp
		floor = capVal
	}
	fee := (bpSum + 9999) / 10000 // ceil(bpSum / 10000)
	if fee > total {
		return total
	}
	return fee
}

// OrbPokemonNet returns the net Orbs received by the seller after market fee.
func OrbPokemonNet(total int64) int64 {
	if total <= 0 {
		return 0
	}
	return total - OrbPokemonFee(total)
}

// PriceForNetOrbs finds the lowest gross listing price whose net payout >= target.
func PriceForNetOrbs(target int64) int64 {
	if target <= 0 {
		return 1
	}
	lo := int64(1)
	hi := int64(math.Ceil(float64(target)*1.2)) + 10
	if hi < 2 {
		hi = 2
	}
	for OrbPokemonNet(hi) < target {
		hi *= 2
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		if OrbPokemonNet(mid) >= target {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

// ShinyFicha describes a shiny Pokémon's market-relevant attributes.
type ShinyFicha struct {
	Name     string  `json:"name"`
	Level    int     `json:"level"`
	Potencia int     `json:"potencia"`
	TmAoe    bool    `json:"tmAoe"`
	Grade    float64 `json:"grade"`
	IVTotal  float64 `json:"ivTotal"`
	Quality  float64 `json:"quality"`
}

func (f ShinyFicha) normPot() int {
	if f.Potencia <= 0 {
		return 1
	}
	return f.Potencia
}

func (f ShinyFicha) groupKey() string {
	aoe := 0
	if f.TmAoe {
		aoe = 1
	}
	return fmt.Sprintf("%s|%d|%d", strings.ToLower(strings.TrimSpace(f.Name)), f.normPot(), aoe)
}

func sameShinyType(a, b ShinyFicha) bool {
	return strings.EqualFold(strings.TrimSpace(a.Name), strings.TrimSpace(b.Name)) &&
		a.normPot() == b.normPot() &&
		a.TmAoe == b.TmAoe
}

// ShinySale is a historical shiny Pokémon sale in Orbs.
type ShinySale struct {
	ID    string     `json:"id"`
	Gross int64      `json:"gross"`
	AtMs  int64      `json:"atMs"`
	Ficha ShinyFicha `json:"ficha"`
}

// ShinyCompetitor is an active open listing of a comparable shiny.
type ShinyCompetitor struct {
	Price int64
	Ficha ShinyFicha
}

// ShinyRulerConfig tunes the log-linear pricing and buy decision model.
type ShinyRulerConfig struct {
	WindowDays    int
	MinNeighbors  int
	PriceWeight   float64 // w: winner's curse weight (default 0.35)
	Discount      float64 // default 1.10
	MinMargin     float64 // default 0.45
	MinProfit     int64   // default 30
	MaxPrice      int64   // default 20000
	ConcGradeMin  float64 // default -0.1
	ConcLevelAbs  int     // default 20
	ConcLevelRel  float64 // default 0.25
	ConcUndercut  int64   // default 1
	LiqMinSales   int     // default 3
	LiqExtraMarg  float64 // default 0.50
}

func DefaultShinyRulerConfig() ShinyRulerConfig {
	return ShinyRulerConfig{
		WindowDays:   14,
		MinNeighbors: 3,
		PriceWeight:  0.35,
		Discount:     1.10,
		MinMargin:    0.45,
		MinProfit:    30,
		MaxPrice:     20000,
		ConcGradeMin: -0.1,
		ConcLevelAbs: 20,
		ConcLevelRel: 0.25,
		ConcUndercut: 1,
		LiqMinSales:  3,
		LiqExtraMarg: 0.50,
	}
}

type ShinyRefResult struct {
	Ref   float64
	N     int
	NLiq  int
	Beta  [2]float64
	Basis string
}

type ShinyBuyDecision struct {
	Buy            bool    `json:"buy"`
	ExpectedProfit int64   `json:"expectedProfit"`
	Ref            float64 `json:"ref"`
	Resale         int64   `json:"resale"`
	NLiq           int     `json:"nLiq"`
	Reason         string  `json:"reason"`
}

type ShinyResaleSuggestion struct {
	Price  int64   `json:"price"`
	Floor  int64   `json:"floor"`
	Steps  []int64 `json:"steps"`
	Reason string  `json:"reason"`
}

func shinyFeatVec(f ShinyFicha) [2]float64 {
	lv := float64(f.Level)
	if lv < 1 {
		lv = 1
	}
	return [2]float64{f.Grade, math.Log(lv)}
}

// EstimateShinySlopes computes fixed-effect pooled OLS slopes [beta_grade, beta_logLevel]
// across all shiny species/potencia/AoE groups with ridge regularization (lambda = 0.5).
func EstimateShinySlopes(sales []ShinySale) [2]float64 {
	groups := map[string][]ShinySale{}
	for _, s := range sales {
		if s.Gross <= 0 || strings.TrimSpace(s.Ficha.Name) == "" {
			continue
		}
		k := s.Ficha.groupKey()
		groups[k] = append(groups[k], s)
	}

	var xtx [2][2]float64
	var xty [2]float64
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		n := float64(len(g))
		var mx [2]float64
		var my float64
		xs := make([][2]float64, len(g))
		ys := make([]float64, len(g))
		for i, s := range g {
			xs[i] = shinyFeatVec(s.Ficha)
			ys[i] = math.Log(float64(s.Gross))
			mx[0] += xs[i][0]
			mx[1] += xs[i][1]
			my += ys[i]
		}
		mx[0] /= n
		mx[1] /= n
		my /= n
		for i := range g {
			dx0 := xs[i][0] - mx[0]
			dx1 := xs[i][1] - mx[1]
			dy := ys[i] - my
			xty[0] += dx0 * dy
			xty[1] += dx1 * dy
			xtx[0][0] += dx0 * dx0
			xtx[0][1] += dx0 * dx1
			xtx[1][0] += dx1 * dx0
			xtx[1][1] += dx1 * dx1
		}
	}
	xtx[0][0] += 0.5
	xtx[1][1] += 0.5
	return solve2x2(xtx, xty)
}

func solve2x2(a [2][2]float64, b [2]float64) [2]float64 {
	det := a[0][0]*a[1][1] - a[0][1]*a[1][0]
	if math.Abs(det) < 1e-12 {
		return [2]float64{}
	}
	return [2]float64{
		(b[0]*a[1][1] - a[0][1]*b[1]) / det,
		(a[0][0]*b[1] - b[0]*a[1][0]) / det,
	}
}

func medianFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2.0
}

// EvaluateShinyReference calculates the log-linear adjusted fair value for a shiny Pokémon.
func EvaluateShinyReference(ficha ShinyFicha, sales []ShinySale, nowMs int64, cfg ShinyRulerConfig, precomputedBeta *[2]float64) ShinyRefResult {
	if cfg.WindowDays <= 0 {
		cfg.WindowDays = 14
	}
	if cfg.MinNeighbors <= 0 {
		cfg.MinNeighbors = 3
	}
	sinceMs := nowMs - int64(cfg.WindowDays)*86_400_000

	var past []ShinySale
	var same []ShinySale
	nLiq := 0
	lvTol := math.Max(20, float64(ficha.Level)*0.25)

	for _, s := range sales {
		if s.Gross <= 0 || s.AtMs >= nowMs || s.AtMs < sinceMs {
			continue
		}
		past = append(past, s)
		if sameShinyType(s.Ficha, ficha) {
			same = append(same, s)
			if math.Abs(float64(s.Ficha.Level-ficha.Level)) <= lvTol {
				nLiq++
			}
		}
	}

	if len(same) < cfg.MinNeighbors {
		return ShinyRefResult{
			N:     len(same),
			NLiq:  nLiq,
			Basis: fmt.Sprintf("poucas vendas da espécie (%d/%d)", len(same), cfg.MinNeighbors),
		}
	}

	var beta [2]float64
	if precomputedBeta != nil {
		beta = *precomputedBeta
	} else {
		beta = EstimateShinySlopes(past)
	}
	x := shinyFeatVec(ficha)
	adjusted := make([]float64, len(same))
	for i, s := range same {
		xv := shinyFeatVec(s.Ficha)
		adjusted[i] = math.Log(float64(s.Gross)) + beta[0]*(x[0]-xv[0]) + beta[1]*(x[1]-xv[1])
	}

	mu := medianFloat64(adjusted)
	return ShinyRefResult{
		Ref:   math.Exp(mu),
		N:     len(adjusted),
		NLiq:  nLiq,
		Beta:  beta,
		Basis: fmt.Sprintf("loglin %d vendas, β=%.2f/%.2f", len(adjusted), beta[0], beta[1]),
	}
}

func cheapestComparableCompetitor(ficha ShinyFicha, comps []ShinyCompetitor, cfg ShinyRulerConfig) int64 {
	var best int64 = math.MaxInt64
	lvTol := math.Max(float64(cfg.ConcLevelAbs), float64(ficha.Level)*cfg.ConcLevelRel)
	for _, c := range comps {
		if c.Price <= 0 || !sameShinyType(c.Ficha, ficha) {
			continue
		}
		if math.Abs(float64(c.Ficha.Level-ficha.Level)) > lvTol {
			continue
		}
		if c.Ficha.Grade < ficha.Grade+cfg.ConcGradeMin {
			continue
		}
		if c.Price < best {
			best = c.Price
		}
	}
	return best
}

// ShouldBuyShiny evaluates whether a shiny Orb listing is profitable to snipe after fees,
// winner's curse adjustment, competitor capping, and low-liquidity extra margin.
func ShouldBuyShiny(
	price int64,
	ficha ShinyFicha,
	sales []ShinySale,
	competitors []ShinyCompetitor,
	nowMs int64,
	cfg ShinyRulerConfig,
	precomputedBeta *[2]float64,
) ShinyBuyDecision {
	if price <= 0 {
		return ShinyBuyDecision{Reason: "preço inválido"}
	}
	if cfg.MaxPrice > 0 && price > cfg.MaxPrice {
		return ShinyBuyDecision{Reason: fmt.Sprintf("preço %d acima do teto %d", price, cfg.MaxPrice)}
	}
	refRes := EvaluateShinyReference(ficha, sales, nowMs, cfg, precomputedBeta)
	if refRes.Ref <= 0 {
		return ShinyBuyDecision{NLiq: refRes.NLiq, Reason: refRes.Basis}
	}

	w := cfg.PriceWeight
	resale := int64(math.Floor(cfg.Discount * math.Exp((1.0-w)*math.Log(refRes.Ref)+w*math.Log(float64(price)))))
	concNote := ""
	if len(competitors) > 0 {
		if compMin := cheapestComparableCompetitor(ficha, competitors, cfg); compMin < math.MaxInt64 {
			if capped := compMin - cfg.ConcUndercut; capped < resale {
				resale = capped
				concNote = fmt.Sprintf(", limitado por concorrente a %d", compMin)
			}
		}
	}

	profit := OrbPokemonNet(resale) - price
	margin := cfg.MinMargin
	liqNote := ""
	if cfg.LiqMinSales > 0 && refRes.NLiq < cfg.LiqMinSales {
		margin += cfg.LiqExtraMarg
		liqNote = fmt.Sprintf("; baixa liquidez (%d vendas, margem %.0f%%)", refRes.NLiq, margin*100)
	}

	required := int64(math.Ceil(margin * float64(price)))
	if cfg.MinProfit > required {
		required = cfg.MinProfit
	}
	buy := profit >= required
	verb := "ignora"
	if buy {
		verb = "compra"
	}
	reason := fmt.Sprintf("%s: revenda %d (ref %.0f%s), lucro %d vs mín %d%s; %s",
		verb, resale, refRes.Ref, concNote, profit, required, liqNote, refRes.Basis)

	return ShinyBuyDecision{
		Buy:            buy,
		ExpectedProfit: profit,
		Ref:            refRes.Ref,
		Resale:         resale,
		NLiq:           refRes.NLiq,
		Reason:         reason,
	}
}

// SuggestResalePrice recommends an optimal resale listing price (with step-down schedule)
// never below the break-even floor after fees.
func SuggestResalePrice(
	paid int64,
	ficha ShinyFicha,
	sales []ShinySale,
	competitors []ShinyCompetitor,
	nowMs int64,
	cfg ShinyRulerConfig,
) ShinyResaleSuggestion {
	floor := PriceForNetOrbs(paid + 1)
	refRes := EvaluateShinyReference(ficha, sales, nowMs, cfg, nil)
	target := floor * 2
	reason := "sem referência: 2× piso"
	if refRes.Ref > 0 {
		w := cfg.PriceWeight
		target = int64(math.Round(cfg.Discount * math.Exp((1.0-w)*math.Log(refRes.Ref)+w*math.Log(float64(paid)))))
		reason = fmt.Sprintf("revenda esperada %d (%s)", target, refRes.Basis)
	}
	if compMin := cheapestComparableCompetitor(ficha, competitors, cfg); compMin < math.MaxInt64 {
		if capped := compMin - cfg.ConcUndercut; capped < target {
			target = capped
			reason += fmt.Sprintf("; %d abaixo do concorrente (%d)", cfg.ConcUndercut, compMin)
		}
	}
	price := target
	if price < floor {
		price = floor
		reason += "; travado no piso"
	}

	rawSteps := []int64{
		price,
		maxInt64(floor, int64(math.Round(float64(price)*0.9))),
		maxInt64(floor, int64(math.Round(float64(price)*0.8))),
		floor,
	}
	seen := map[int64]bool{}
	var steps []int64
	for _, s := range rawSteps {
		if !seen[s] {
			seen[s] = true
			steps = append(steps, s)
		}
	}
	return ShinyResaleSuggestion{
		Price:  price,
		Floor:  floor,
		Steps:  steps,
		Reason: reason,
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
