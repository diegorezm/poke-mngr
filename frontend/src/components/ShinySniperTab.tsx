import { useEffect, useState } from "react";
import { Crosshair, Radar, RefreshCw, Save, Search, Sparkles } from "lucide-react";
import { GlobalSettings, RadarPriceEstimate, ShinySniperStatus } from "../lib/types";
import { api } from "../lib/api";

function actionBadge(action: string): { label: string; cls: string } {
  switch (action) {
    case "bought":
      return { label: "COMPROU", cls: "bg-emerald-500/20 text-[var(--ink-accent-green)] border-emerald-500/40" };
    case "scheduled":
      return { label: "SORTEIO", cls: "bg-blue-500/20 text-[var(--ink-accent-sky)] border-blue-500/40" };
    case "shadow_buy":
      return { label: "SOMBRA ✓", cls: "bg-amber-500/20 text-[var(--ink-accent-amber)] border-amber-500/40" };
    case "missed":
      return { label: "PERDEU", cls: "bg-red-500/15 text-[var(--ink-accent-rose)] border-red-500/35" };
    default:
      return { label: "IGNOROU", cls: "bg-[var(--panel-alt)] text-[var(--ink-muted)] border-[var(--border-mid)]" };
  }
}

export function ShinySniperTab({
  settings,
  onSettingsChange,
  onToast,
}: {
  settings: GlobalSettings;
  onSettingsChange: (gs: GlobalSettings) => void;
  onToast: (msg: string) => void;
}) {
  const [gs, setGs] = useState<GlobalSettings>(settings);
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState<ShinySniperStatus | null>(null);
  const [loadingStatus, setLoadingStatus] = useState(false);

  // Radar lookup
  const [speciesQuery, setSpeciesQuery] = useState("");
  const [radarRes, setRadarRes] = useState<RadarPriceEstimate | null>(null);
  const [radarBusy, setRadarBusy] = useState(false);

  useEffect(() => {
    setGs(settings);
  }, [settings]);

  const loadStatus = async () => {
    setLoadingStatus(true);
    try {
      const st = await api.getShinySniperStatus();
      setStatus(st);
    } catch (e) {
      onToast(`Erro ao carregar status do Shiny Sniper: ${String(e)}`);
    }
    setLoadingStatus(false);
  };

  useEffect(() => {
    loadStatus();
    const id = window.setInterval(loadStatus, 10000);
    return () => window.clearInterval(id);
  }, []);

  const handleSave = async () => {
    const payload = { ...gs };
    setSaving(true);
    try {
      await api.updateSettings(payload);
      onSettingsChange(payload);
      onToast("Configurações do Sniper de Shinies salvas!");
      loadStatus();
    } catch (e) {
      onToast(`Erro ao salvar: ${String(e)}`);
    }
    setSaving(false);
  };

  const handleRadarSearch = async () => {
    const q = speciesQuery.trim();
    if (!q) return;
    setRadarBusy(true);
    try {
      const est = await api.getRadarShinyPrice(q);
      setRadarRes(est);
    } catch (e) {
      onToast(`Erro no Radar: ${String(e)}`);
    }
    setRadarBusy(false);
  };

  const events = status?.events ?? [];

  return (
    <div className="space-y-4 text-xs">
      {/* Radar Quick Lookup */}
      <div className="px-box p-4 space-y-3">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div className="flex items-center gap-2 font-bold text-sm text-[var(--ink)]">
            <Radar className="w-4 h-4 text-[var(--ink-accent-sky)]" />
            Radar de Preços Shiny (radar-pokeidle.github.io)
          </div>
          <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)] font-semibold">
            <input
              type="checkbox"
              checked={gs.radarEnabled}
              onChange={(e) => setGs({ ...gs, radarEnabled: e.target.checked })}
            />
            Atualizar Radar a cada 6h (também enriquece alertas de Shiny)
          </label>
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          <input
            value={speciesQuery}
            onChange={(e) => setSpeciesQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") handleRadarSearch();
            }}
            placeholder="Consultar espécie shiny (ex.: Larvitar, Gengar, Tyranitar)..."
            className="ds-input flex-1 min-w-[220px] px-3 py-1.5"
          />
          <button
            type="button"
            disabled={radarBusy}
            onClick={handleRadarSearch}
            className="ds-btn ds-btn-blue ds-btn-sm"
          >
            <Search className="w-3.5 h-3.5" />
            {radarBusy ? "Consultando..." : "Consultar Radar"}
          </button>
        </div>

        {radarRes && (
          <div className="px-inset p-3 grid grid-cols-2 sm:grid-cols-5 gap-2">
            <div>
              <div className="text-[10px] text-[var(--ink-muted)] font-semibold">ESPÉCIE</div>
              <div className="font-bold text-[var(--ink)] flex items-center gap-1">
                <Sparkles className="w-3.5 h-3.5 text-[var(--ink-accent-amber)]" />
                {radarRes.species}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-[var(--ink-muted)] font-semibold">MEDIANA 14D</div>
              <div className="font-mono-num font-bold text-[var(--ink)]">
                {radarRes.median14d > 0
                  ? `${radarRes.median14d.toLocaleString("pt-BR")} Orbs (${radarRes.sales14d}v)`
                  : "Sem vendas"}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-[var(--ink-muted)] font-semibold">MENOR ANÚNCIO</div>
              <div className="font-mono-num font-bold text-[var(--ink)]">
                {radarRes.lowestAd > 0
                  ? `${radarRes.lowestAd.toLocaleString("pt-BR")} Orbs (${radarRes.openAds})`
                  : "Nenhum"}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-[var(--ink-muted)] font-semibold">SUGERIDO</div>
              <div className="font-mono-num font-bold text-[var(--ink-accent-green)]">
                {radarRes.suggested > 0
                  ? `${radarRes.suggested.toLocaleString("pt-BR")} Orbs`
                  : "—"}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-[var(--ink-muted)] font-semibold">LÍQUIDO (TAXA)</div>
              <div className="font-mono-num font-bold text-[var(--ink-accent-sky)]">
                {radarRes.netOrbs > 0
                  ? `${radarRes.netOrbs.toLocaleString("pt-BR")} Orbs (≈ US$ ${radarRes.estimatedUsd || "0.00"})`
                  : "—"}
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Statistical Shiny Sniper Ruler Config */}
      <div className="px-box p-4 space-y-3">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div className="flex items-center gap-2 font-bold text-sm text-[var(--ink)]">
            <Crosshair className="w-4 h-4 text-[var(--dex-red)]" />
            Régua Estatística — Sniper de Shinies (Log-Linear)
          </div>
          <div className="flex items-center gap-2">
            <select
              value={gs.shinySniperMode || "off"}
              onChange={(e) => setGs({ ...gs, shinySniperMode: e.target.value })}
              className="ds-input px-2.5 py-1.5 font-bold"
            >
              <option value="off">Desligado</option>
              <option value="observe">Observar (Modo Sombra · sem gastar)</option>
              <option value="buy">Comprar Sozinho (gasta Gemas)</option>
            </select>
            <button
              type="button"
              disabled={saving}
              onClick={handleSave}
              className="ds-btn ds-btn-green ds-btn-sm"
            >
              <Save className="w-3.5 h-3.5" />
              {saving ? "Salvando..." : "Salvar"}
            </button>
          </div>
        </div>

        <p className="text-[11px] text-[var(--ink-muted)]">
          Ajusta vendas reais dos últimos 14 dias por nota e log(nível), aplica taxa progressiva exata (13%/10%/7,5%), corrige a maldição do vencedor e exige margem extra em baixa liquidez. Recomendado testar primeiro em <b>Observar (Sombra)</b>.
        </p>

        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Preço máx / Shiny (Orbs)
            </label>
            <input
              type="number"
              min={50}
              value={gs.shinySniperMaxPrice}
              onChange={(e) =>
                setGs({ ...gs, shinySniperMaxPrice: Math.max(50, Number(e.target.value) || 1500) })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Orçamento diário (Orbs)
            </label>
            <input
              type="number"
              min={0}
              value={gs.shinySniperDailyOrbs}
              onChange={(e) =>
                setGs({ ...gs, shinySniperDailyOrbs: Math.max(0, Number(e.target.value) || 0) })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Máx compras / dia
            </label>
            <input
              type="number"
              min={1}
              max={50}
              value={gs.shinySniperDailyQty}
              onChange={(e) =>
                setGs({ ...gs, shinySniperDailyQty: Math.max(1, Number(e.target.value) || 3) })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Reserva mín. saldo (Orbs)
            </label>
            <input
              type="number"
              min={0}
              value={gs.shinySniperReserve}
              onChange={(e) =>
                setGs({ ...gs, shinySniperReserve: Math.max(0, Number(e.target.value) || 0) })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>

          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Margem mín. lucro (%)
            </label>
            <input
              type="number"
              min={5}
              max={300}
              value={Math.round((gs.shinySniperMinMargin || 0.45) * 100)}
              onChange={(e) =>
                setGs({
                  ...gs,
                  shinySniperMinMargin: Math.max(5, Number(e.target.value) || 45) / 100,
                })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Lucro mín. (Orbs)
            </label>
            <input
              type="number"
              min={1}
              value={gs.shinySniperMinProfit}
              onChange={(e) =>
                setGs({ ...gs, shinySniperMinProfit: Math.max(1, Number(e.target.value) || 30) })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Anti-Isca Sniper Itens (%)
            </label>
            <input
              type="number"
              min={0}
              max={50}
              value={gs.sniperAntiBaitPct}
              onChange={(e) =>
                setGs({
                  ...gs,
                  sniperAntiBaitPct: Math.max(0, Math.min(50, Number(e.target.value) || 0)),
                })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
              title="Ignora anúncios de itens abaixo de X% da média 7d (isca de manipulação)"
            />
          </div>
          <div>
            <label className="block text-[var(--ink-muted)] font-semibold mb-1">
              Teto diário global Itens (Orbs)
            </label>
            <input
              type="number"
              min={0}
              value={gs.sniperDailyBudgetOrbs}
              onChange={(e) =>
                setGs({
                  ...gs,
                  sniperDailyBudgetOrbs: Math.max(0, Number(e.target.value) || 0),
                })
              }
              className="ds-input w-full px-2.5 py-1.5 font-mono-num"
              title="0 = usa apenas o orçamento por regra"
            />
          </div>
        </div>
      </div>

      {/* Live Telemetry & Shadow/Buy Log */}
      <div className="px-box p-4 space-y-3">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div className="flex items-center gap-3 flex-wrap">
            <span className="font-bold text-sm text-[var(--ink)]">
              Decisões Recentes ({events.length})
            </span>
            <span className="px-inset px-2 py-1 font-mono-num text-[11px] text-[var(--ink-muted)]">
              Amostra 14d: <b className="text-[var(--ink)]">{status?.salesCached ?? 0}</b> vendas
            </span>
            <span className="px-inset px-2 py-1 font-mono-num text-[11px] text-[var(--ink-muted)]">
              Hoje: <b className="text-[var(--ink)]">{status?.todaySpent ?? 0} Orbs</b> ({status?.todayCount ?? 0} compras)
            </span>
            {(status?.inFlightCount ?? 0) > 0 && (
              <span className="px-2 py-1 rounded bg-blue-500/15 text-[var(--ink-accent-sky)] font-mono-num font-bold text-[11px]">
                {status?.inFlightCount} em sorteio
              </span>
            )}
          </div>
          <button
            type="button"
            disabled={loadingStatus}
            onClick={loadStatus}
            className="ds-btn ds-btn-slate ds-btn-sm"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loadingStatus ? "animate-spin" : ""}`} />
            Atualizar
          </button>
        </div>

        {events.length === 0 ? (
          <div className="px-inset p-6 text-center text-[var(--ink-muted)]">
            Nenhuma avaliação registrada ainda. Ative o modo <b>Observar (Sombra)</b> ou <b>Comprar</b> com uma conta online para começar.
          </div>
        ) : (
          <div className="space-y-1.5 max-h-[360px] overflow-y-auto">
            {events.map((ev, idx) => {
              const badge = actionBadge(ev.action);
              return (
                <div
                  key={`${ev.listingId}-${ev.atMs}-${idx}`}
                  className="px-inset px-3 py-2 flex items-start justify-between gap-3 flex-wrap"
                >
                  <div className="space-y-0.5 min-w-0 flex-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className={`px-1.5 py-0.5 rounded border text-[10px] font-bold ${badge.cls}`}>
                        {badge.label}
                      </span>
                      <span className="font-bold text-[var(--ink)]">
                        #{ev.listingId} Shiny {ev.species} Nv.{ev.level}
                      </span>
                      <span className="font-mono-num text-[11px] text-[var(--ink-muted)]">
                        Nota {ev.grade.toFixed(2)}
                      </span>
                      {ev.accountNick && (
                        <span className="text-[11px] font-semibold text-[var(--ink-accent-sky)]">
                          @{ev.accountNick}
                        </span>
                      )}
                    </div>
                    <div className="text-[11px] text-[var(--ink-muted)] truncate" title={ev.reason}>
                      {ev.reason}
                    </div>
                  </div>
                  <div className="text-right font-mono-num shrink-0">
                    <div className="font-bold text-[var(--ink)]">
                      {ev.price.toLocaleString("pt-BR")} Orbs
                    </div>
                    <div
                      className={`text-[11px] font-semibold ${
                        ev.expectedProfit >= 0
                          ? "text-[var(--ink-accent-green)]"
                          : "text-[var(--ink-accent-rose)]"
                      }`}
                    >
                      {ev.expectedProfit >= 0 ? "+" : ""}
                      {ev.expectedProfit.toLocaleString("pt-BR")} est.
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
