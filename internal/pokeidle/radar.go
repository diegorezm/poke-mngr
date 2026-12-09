package pokeidle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	radarHistoryURL = "https://radar-pokeidle.github.io/dados/historico.json"
	radarMarketURL  = "https://radar-pokeidle.github.io/dados/mercado.json"
	radarRefreshTTL = 6 * time.Hour
)

type radarDayPoint struct {
	Data    string  `json:"data"`
	Mediana float64 `json:"mediana"`
	Vendas  int     `json:"vendas"`
}

type radarOpenAd struct {
	Nome     string  `json:"nome"`
	Nivel    int     `json:"nivel"`
	Nota     float64 `json:"nota"`
	Potencia int     `json:"potencia"`
	Preco    int64   `json:"preco"`
	Shiny    bool    `json:"shiny"`
}

// RadarPriceEstimate summarizes a species' shiny market value from Radar 14d history + open listings.
type RadarPriceEstimate struct {
	Species      string `json:"species"`
	Median14d    int64  `json:"median14d"`
	Sales14d     int    `json:"sales14d"`
	LowestAd     int64  `json:"lowestAd"`
	OpenAds      int    `json:"openAds"`
	Suggested    int64  `json:"suggested"`
	NetOrbs      int64  `json:"netOrbs"`
	EstimatedUSD string `json:"estimatedUsd,omitempty"`
	Summary      string `json:"summary,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

// RadarService caches public shiny market history and listings from radar-pokeidle.github.io.
type RadarService struct {
	mu      sync.RWMutex
	loadMu  sync.Mutex
	client  *http.Client
	enabled bool

	hist      map[string][]radarDayPoint // lower(species) -> daily shiny points
	openAds   map[string][]radarOpenAd   // lower(species) -> open shiny ads
	updatedAt string
	loadedAt  time.Time
}

func NewRadarService(enabled bool) *RadarService {
	return &RadarService{
		client:  &http.Client{Timeout: 20 * time.Second},
		enabled: enabled,
		hist:    map[string][]radarDayPoint{},
		openAds: map[string][]radarOpenAd{},
	}
}

func (rs *RadarService) SetEnabled(enabled bool) {
	rs.mu.Lock()
	rs.enabled = enabled
	rs.mu.Unlock()
}

func (rs *RadarService) EnsureLoaded(ctx context.Context) {
	rs.mu.RLock()
	enabled := rs.enabled
	fresh := !rs.loadedAt.IsZero() && time.Since(rs.loadedAt) < radarRefreshTTL
	rs.mu.RUnlock()
	if !enabled || fresh {
		return
	}

	rs.loadMu.Lock()
	defer rs.loadMu.Unlock()

	rs.mu.RLock()
	enabled = rs.enabled
	fresh = !rs.loadedAt.IsZero() && time.Since(rs.loadedAt) < radarRefreshTTL
	rs.mu.RUnlock()
	if !enabled || fresh {
		return
	}

	fetch := func(u string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		resp, err := rs.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	}

	histRaw, err := fetch(radarHistoryURL)
	if err != nil {
		log.Printf("[radar] indisponível (historico): %v", err)
		return
	}
	var histDoc struct {
		GeradoEm string `json:"geradoEm"`
		Especies map[string]struct {
			Shiny []radarDayPoint `json:"shiny"`
		} `json:"especies"`
	}
	if err := json.Unmarshal(histRaw, &histDoc); err != nil {
		log.Printf("[radar] erro ao decodificar historico: %v", err)
		return
	}

	hist := make(map[string][]radarDayPoint, len(histDoc.Especies))
	for name, sp := range histDoc.Especies {
		if len(sp.Shiny) > 0 {
			hist[strings.ToLower(strings.TrimSpace(name))] = sp.Shiny
		}
	}

	openAds := map[string][]radarOpenAd{}
	if mktRaw, err := fetch(radarMarketURL); err == nil {
		var mktDoc struct {
			Mercado struct {
				Anuncios []radarOpenAd `json:"anuncios"`
			} `json:"mercado"`
		}
		if json.Unmarshal(mktRaw, &mktDoc) == nil {
			for _, ad := range mktDoc.Mercado.Anuncios {
				if ad.Shiny && ad.Preco > 0 && ad.Nome != "" {
					k := strings.ToLower(strings.TrimSpace(ad.Nome))
					openAds[k] = append(openAds[k], ad)
				}
			}
		}
	}

	rs.mu.Lock()
	rs.hist = hist
	rs.openAds = openAds
	rs.updatedAt = histDoc.GeradoEm
	rs.loadedAt = time.Now()
	rs.mu.Unlock()

	log.Printf("[radar] carregado: %d espécies com histórico shiny", len(hist))
}

func (rs *RadarService) RunLoop(ctx context.Context) {
	rs.EnsureLoaded(ctx)
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rs.EnsureLoaded(ctx)
		}
	}
}

// ShinyMedian14d returns the 14-day sales-weighted median in Orbs for a species (or fallback if missing).
func (rs *RadarService) ShinyMedian14d(species string, fallback float64) float64 {
	if rs == nil || strings.TrimSpace(species) == "" {
		return fallback
	}
	est := rs.SuggestShinyPrice(species)
	if est.Median14d > 0 {
		return float64(est.Median14d)
	}
	return fallback
}

// SuggestShinyPrice computes the recommended shiny listing price (Orbs + net + USD) for a species.
func (rs *RadarService) SuggestShinyPrice(species string) RadarPriceEstimate {
	out := RadarPriceEstimate{Species: strings.TrimSpace(species)}
	if rs == nil || out.Species == "" {
		return out
	}
	key := strings.ToLower(out.Species)

	rs.mu.RLock()
	serie := rs.hist[key]
	ads := rs.openAds[key]
	out.UpdatedAt = rs.updatedAt
	rs.mu.RUnlock()

	if len(serie) > 14 {
		serie = serie[len(serie)-14:]
	}
	var weighted []float64
	salesTotal := 0
	for _, d := range serie {
		if d.Mediana <= 0 {
			continue
		}
		w := d.Vendas
		if w < 1 {
			w = 1
		}
		if w > 50 {
			w = 50
		}
		salesTotal += d.Vendas
		for i := 0; i < w; i++ {
			weighted = append(weighted, d.Mediana)
		}
	}
	if len(weighted) > 0 {
		sort.Float64s(weighted)
		out.Median14d = int64(math.Round(weighted[(len(weighted)-1)/2]))
		out.Sales14d = salesTotal
	}

	out.OpenAds = len(ads)
	for _, ad := range ads {
		if ad.Preco > 0 && (out.LowestAd == 0 || ad.Preco < out.LowestAd) {
			out.LowestAd = ad.Preco
		}
	}

	base := out.Median14d
	if base == 0 {
		base = out.LowestAd
	}
	if base > 0 {
		suggested := base
		if out.Median14d > 0 && out.LowestAd > 0 {
			floor := int64(math.Round(float64(out.Median14d) * 0.8))
			capAd := out.LowestAd - 1
			if capAd > out.Median14d {
				capAd = out.Median14d
			}
			if capAd < floor {
				suggested = floor
			} else {
				suggested = capAd
			}
		}
		out.Suggested = suggested
		out.NetOrbs = OrbPokemonNet(suggested)
		out.EstimatedUSD = fmt.Sprintf("%.2f", float64(out.NetOrbs)*0.009)
		if out.Median14d > 0 {
			if out.LowestAd > 0 {
				out.Summary = fmt.Sprintf("mediana 14d (%d vendas): %d Orbs · menor anúncio: %d Orbs", out.Sales14d, out.Median14d, out.LowestAd)
			} else {
				out.Summary = fmt.Sprintf("mediana 14d (%d vendas): %d Orbs", out.Sales14d, out.Median14d)
			}
		} else {
			out.Summary = fmt.Sprintf("menor anúncio aberto: %d Orbs", out.LowestAd)
		}
	}
	return out
}
