package pokeidle

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"poke-mngr/internal/config"
)

type ShinySniperEvent struct {
	AtMs           int64   `json:"atMs"`
	Action         string  `json:"action"` // "shadow_buy" | "shadow_skip" | "scheduled" | "bought" | "missed"
	ListingID      int     `json:"listingId"`
	Species        string  `json:"species"`
	Level          int     `json:"level"`
	Grade          float64 `json:"grade"`
	Price          int64   `json:"price"`
	Ref            int64   `json:"ref"`
	Resale         int64   `json:"resale"`
	ExpectedProfit int64   `json:"expectedProfit"`
	AccountNick    string  `json:"accountNick,omitempty"`
	Reason         string  `json:"reason"`
}

type ShinySniperStatus struct {
	Mode          string             `json:"mode"`
	SalesCached   int                `json:"salesCached"`
	TodayDay      string             `json:"todayDay"`
	TodaySpent    int64              `json:"todaySpent"`
	TodayCount    int                `json:"todayCount"`
	InFlightCount int                `json:"inFlightCount"`
	Events        []ShinySniperEvent `json:"events"`
}

// ShinySniper polls recent shiny listings on the market, prices them with the log-linear
// statistical ruler, logs shadow decisions in "observe" mode, or snipes at `compravelEm` in "buy" mode.
type ShinySniper struct {
	mgr *AccountManager

	mu            sync.Mutex
	sales         map[string]ShinySale
	lastSalesSync time.Time
	lastPollAt    time.Time
	seenAds       map[int]time.Time
	inFlightAds   map[int]int64 // listingId -> reserved orbs
	todayDay      string
	todaySpent    int64
	todayCount    int
	events        []ShinySniperEvent
}

func NewShinySniper(mgr *AccountManager) *ShinySniper {
	return &ShinySniper{
		mgr:         mgr,
		sales:       map[string]ShinySale{},
		seenAds:     map[int]time.Time{},
		inFlightAds: map[int]int64{},
		todayDay:    time.Now().Format("2006-01-02"),
	}
}

func (ss *ShinySniper) Status() ShinySniperStatus {
	gs := ss.mgr.Settings()
	mode := gs.ShinySniperMode
	if mode == "" {
		mode = "off"
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.rollDayLocked()
	evCopy := make([]ShinySniperEvent, len(ss.events))
	copy(evCopy, ss.events)
	return ShinySniperStatus{
		Mode:          mode,
		SalesCached:   len(ss.sales),
		TodayDay:      ss.todayDay,
		TodaySpent:    ss.todaySpent,
		TodayCount:    ss.todayCount,
		InFlightCount: len(ss.inFlightAds),
		Events:        evCopy,
	}
}

func (ss *ShinySniper) rollDayLocked() {
	day := time.Now().Format("2006-01-02")
	if ss.todayDay != day {
		ss.todayDay = day
		ss.todaySpent = 0
		ss.todayCount = 0
	}
}

func (ss *ShinySniper) pushEventLocked(ev ShinySniperEvent) {
	ss.events = append([]ShinySniperEvent{ev}, ss.events...)
	if len(ss.events) > 50 {
		ss.events = ss.events[:50]
	}
}

// Tick is invoked periodically by MarketService.RunRuleLoop.
func (ss *ShinySniper) Tick(ctx context.Context) {
	gs := ss.mgr.Settings()
	mode := strings.ToLower(strings.TrimSpace(gs.ShinySniperMode))
	if mode != "observe" && mode != "buy" {
		return
	}

	conn := ss.mgr.PickOnlineConnection(0)
	if conn == nil {
		return
	}

	now := time.Now()
	ss.mu.Lock()
	needSales := ss.lastSalesSync.IsZero() || now.Sub(ss.lastSalesSync) >= 15*time.Minute
	needPoll := ss.lastPollAt.IsZero() || now.Sub(ss.lastPollAt) >= 8*time.Second
	if needSales {
		ss.lastSalesSync = now
	}
	if needPoll {
		ss.lastPollAt = now
	}
	// Prune old seen ads (> 30 min) and sales (> 15 days)
	for id, at := range ss.seenAds {
		if now.Sub(at) > 30*time.Minute {
			delete(ss.seenAds, id)
		}
	}
	cutoffMs := now.Add(-15 * 24 * time.Hour).UnixMilli()
	for id, s := range ss.sales {
		if s.AtMs < cutoffMs {
			delete(ss.sales, id)
		}
	}
	ss.mu.Unlock()

	if needSales {
		ss.syncGlobalSales(ctx, conn)
	}
	if needPoll {
		ss.pollRecentShinies(ctx, conn, gs, mode)
	}
}

func (ss *ShinySniper) syncGlobalSales(ctx context.Context, conn *AccountConnection) {
	// Fetch first 3 pages of recent global Pokémon Orb sales for the ruler's 14d sample.
	for page := 0; page < 3; page++ {
		resp, err := conn.Market().QueryTapeFiltered(ctx, "global", page, map[string]any{
			"tipo":  "pokemon",
			"moeda": "orb",
			"shiny": true,
		})
		if err != nil {
			return
		}
		rows := asSlice(resp["linhas"])
		if len(rows) == 0 {
			break
		}
		ss.mu.Lock()
		for _, raw := range rows {
			row := asMap(raw)
			if row == nil || asString(row["tipo"]) != "pokemon" || asString(row["moeda"]) != "orb" {
				continue
			}
			ficha := asMap(row["ficha"])
			if ficha == nil || !asBool(ficha["shiny"]) {
				continue
			}
			gross := asInt64(row["bruto"])
			if gross <= 0 {
				gross = asInt64(row["preco"])
			}
			atMs := asInt64(row["em"])
			if gross <= 0 || atMs <= 0 {
				continue
			}
			saleID := idString(row["id"])
			if saleID == "" {
				saleID = fmt.Sprintf("%d-%s-%d", atMs, asString(ficha["nome"]), gross)
			}
			ss.sales[saleID] = ShinySale{
				ID:    saleID,
				Gross: gross,
				AtMs:  atMs,
				Ficha: parseShinyFicha(ficha),
			}
		}
		ss.mu.Unlock()
	}
}

func (ss *ShinySniper) pollRecentShinies(ctx context.Context, conn *AccountConnection, gs config.GlobalSettings, mode string) {
	resp, err := conn.Market().QueryVitrine(ctx, map[string]any{
		"tipo":    "pokemon",
		"moeda":   "orb",
		"soShiny": true,
		"ordem":   "recentes",
		"pagina":  0,
	})
	if err != nil {
		return
	}
	ads := asSlice(resp["linhas"])
	if len(ads) == 0 {
		ads = asSlice(resp["anuncios"])
	}
	if len(ads) == 0 {
		return
	}

	ss.mu.Lock()
	salesSlice := make([]ShinySale, 0, len(ss.sales))
	for _, s := range ss.sales {
		salesSlice = append(salesSlice, s)
	}
	ss.mu.Unlock()

	if len(salesSlice) == 0 {
		return
	}

	cfg := rulerConfigFromSettings(gs)
	beta := EstimateShinySlopes(salesSlice)
	srvNowMs := conn.ServerNowMs()

	// Build competitor list from current vitrine snapshot
	allComps := make([]ShinyCompetitor, 0, len(ads))
	for _, raw := range ads {
		a := asMap(raw)
		if a == nil {
			continue
		}
		f := asMap(a["ficha"])
		if f == nil || !asBool(f["shiny"]) {
			continue
		}
		allComps = append(allComps, ShinyCompetitor{
			Price: asInt64(a["preco"]),
			Ficha: parseShinyFicha(f),
		})
	}

	for _, raw := range ads {
		a := asMap(raw)
		if a == nil {
			continue
		}
		adID := asInt(a["id"])
		price := asInt64(a["preco"])
		fRaw := asMap(a["ficha"])
		if adID <= 0 || price <= 0 || fRaw == nil || !asBool(fRaw["shiny"]) {
			continue
		}

		ss.mu.Lock()
		_, alreadySeen := ss.seenAds[adID]
		if !alreadySeen {
			ss.seenAds[adID] = time.Now()
		}
		ss.mu.Unlock()
		if alreadySeen {
			continue
		}

		ficha := parseShinyFicha(fRaw)
		// Exclude this exact listing price once from competitors
		comps := make([]ShinyCompetitor, 0, len(allComps))
		skippedSelf := false
		for _, c := range allComps {
			if !skippedSelf && c.Price == price && sameShinyType(c.Ficha, ficha) && c.Ficha.Level == ficha.Level && c.Ficha.Grade == ficha.Grade {
				skippedSelf = true
				continue
			}
			comps = append(comps, c)
		}

		dec := ShouldBuyShiny(price, ficha, salesSlice, comps, srvNowMs, cfg, &beta)
		ev := ShinySniperEvent{
			AtMs:           time.Now().UnixMilli(),
			ListingID:      adID,
			Species:        ficha.Name,
			Level:          ficha.Level,
			Grade:          ficha.Grade,
			Price:          price,
			Ref:            int64(dec.Ref),
			Resale:         dec.Resale,
			ExpectedProfit: dec.ExpectedProfit,
			Reason:         dec.Reason,
		}

		if !dec.Buy {
			if dec.Ref > 0 {
				ev.Action = "shadow_skip"
				ss.mu.Lock()
				ss.pushEventLocked(ev)
				ss.mu.Unlock()
			}
			continue
		}

		if mode == "observe" {
			ev.Action = "shadow_buy"
			ss.mu.Lock()
			ss.pushEventLocked(ev)
			ss.mu.Unlock()
			log.Printf("[shiny-sniper/sombra] compraria #%d Shiny %s Nv%d por %d Orbs (%s)", adID, ficha.Name, ficha.Level, price, dec.Reason)
			continue
		}

		// mode == "buy": pick eligible account with sufficient Orbs above reserve and budget remaining
		buyableAt := asInt64(a["compravelEm"])
		ss.scheduleShinyBuy(ctx, adID, price, buyableAt, ficha, dec, gs)
	}
}

func (ss *ShinySniper) scheduleShinyBuy(
	ctx context.Context,
	adID int,
	price int64,
	buyableAtMs int64,
	ficha ShinyFicha,
	dec ShinyBuyDecision,
	gs config.GlobalSettings,
) {
	buyer := ss.pickBuyerAccount(price, gs.ShinySniperReserve)
	if buyer == nil {
		log.Printf("[shiny-sniper] sem conta com Orbs suficientes acima da reserva (%d) para #%d (%d Orbs)", gs.ShinySniperReserve, adID, price)
		return
	}

	ss.mu.Lock()
	ss.rollDayLocked()
	var reserved int64
	for _, v := range ss.inFlightAds {
		reserved += v
	}
	if gs.ShinySniperDailyOrbs > 0 && ss.todaySpent+reserved+price > gs.ShinySniperDailyOrbs {
		ss.mu.Unlock()
		log.Printf("[shiny-sniper] orçamento diário atingido (%d/%d Orbs)", ss.todaySpent+reserved, gs.ShinySniperDailyOrbs)
		return
	}
	if gs.ShinySniperDailyQty > 0 && ss.todayCount+len(ss.inFlightAds) >= gs.ShinySniperDailyQty {
		ss.mu.Unlock()
		log.Printf("[shiny-sniper] limite diário de compras atingido (%d/%d)", ss.todayCount+len(ss.inFlightAds), gs.ShinySniperDailyQty)
		return
	}
	if _, dup := ss.inFlightAds[adID]; dup {
		ss.mu.Unlock()
		return
	}
	ss.inFlightAds[adID] = price
	ss.pushEventLocked(ShinySniperEvent{
		AtMs:           time.Now().UnixMilli(),
		Action:         "scheduled",
		ListingID:      adID,
		Species:        ficha.Name,
		Level:          ficha.Level,
		Grade:          ficha.Grade,
		Price:          price,
		Ref:            int64(dec.Ref),
		Resale:         dec.Resale,
		ExpectedProfit: dec.ExpectedProfit,
		AccountNick:    buyer.Account().Nick,
		Reason:         dec.Reason,
	})
	ss.mu.Unlock()

	go func() {
		defer func() {
			ss.mu.Lock()
			delete(ss.inFlightAds, adID)
			ss.mu.Unlock()
		}()

		if buyableAtMs > 0 {
			if err := buyer.Market().SleepUntilServer(ctx, buyableAtMs+20); err != nil {
				return
			}
		}

		// Re-check reserve right before firing
		snap := buyer.Snapshot()
		if snap.State != StateOnline || snap.Orbs-price < gs.ShinySniperReserve {
			return
		}

		res, err := buyer.Market().BuyWithLottery(ctx, adID, 1, price, "orb")
		bought := err == nil && res.Status == "comprado"
		ss.mu.Lock()
		ss.rollDayLocked()
		ev := ShinySniperEvent{
			AtMs:           time.Now().UnixMilli(),
			ListingID:      adID,
			Species:        ficha.Name,
			Level:          ficha.Level,
			Grade:          ficha.Grade,
			Price:          price,
			Ref:            int64(dec.Ref),
			Resale:         dec.Resale,
			ExpectedProfit: dec.ExpectedProfit,
			AccountNick:    buyer.Account().Nick,
			Reason:         res.Detail,
		}
		if bought {
			ss.todaySpent += price
			ss.todayCount++
			ev.Action = "bought"
		} else {
			ev.Action = "missed"
		}
		ss.pushEventLocked(ev)
		ss.mu.Unlock()

		if bought {
			ss.mgr.Notifier().Send(DiscordEmbed{
				Title:       fmt.Sprintf("🛒 Shiny Sniper Comprou — %s", buyer.Account().Nick),
				Description: fmt.Sprintf("**Shiny %s Nv%d** (nota %.2f) por **%d Orbs**\nRevenda est.: %d Orbs (lucro +%d)", ficha.Name, ficha.Level, ficha.Grade, price, dec.Resale, dec.ExpectedProfit),
				Color:       ColorGreen,
			})
		}
	}()
}

func (ss *ShinySniper) pickBuyerAccount(price, reserve int64) *AccountConnection {
	ss.mgr.mu.RLock()
	conns := make([]*AccountConnection, 0, len(ss.mgr.conns))
	for _, c := range ss.mgr.conns {
		conns = append(conns, c)
	}
	ss.mgr.mu.RUnlock()

	var best *AccountConnection
	var bestOrbs int64
	for _, c := range conns {
		if !c.IsOnline() {
			continue
		}
		snap := c.Snapshot()
		if snap.Orbs-price >= reserve && snap.Orbs > bestOrbs {
			best = c
			bestOrbs = snap.Orbs
		}
	}
	return best
}

func parseShinyFicha(f map[string]any) ShinyFicha {
	return ShinyFicha{
		Name:     asString(f["nome"]),
		Level:    asInt(f["level"]),
		Potencia: asInt(f["potencia"]),
		TmAoe:    asBool(f["tmAoe"]) || asBool(f["aoe"]),
		Grade:    asFloat(f["nota"]),
		IVTotal:  asFloat(f["ivTotal"]),
		Quality:  asFloat(f["quality"]),
	}
}

func rulerConfigFromSettings(gs config.GlobalSettings) ShinyRulerConfig {
	cfg := DefaultShinyRulerConfig()
	if gs.ShinySniperMaxPrice > 0 {
		cfg.MaxPrice = gs.ShinySniperMaxPrice
	}
	if gs.ShinySniperMinMargin > 0 {
		cfg.MinMargin = gs.ShinySniperMinMargin
	}
	if gs.ShinySniperMinProfit > 0 {
		cfg.MinProfit = gs.ShinySniperMinProfit
	}
	if gs.ShinySniperMinSales > 0 {
		cfg.MinNeighbors = gs.ShinySniperMinSales
	}
	if gs.ShinySniperDiscount > 0 {
		cfg.Discount = gs.ShinySniperDiscount
	}
	if gs.ShinySniperPriceWeight >= 0 && gs.ShinySniperPriceWeight <= 1 {
		cfg.PriceWeight = gs.ShinySniperPriceWeight
	}
	return cfg
}
