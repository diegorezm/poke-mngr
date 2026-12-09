import { useEffect, useState } from "react";
import { Bot, Compass, Eye, Flame, Save, ShieldCheck, Sparkles, Swords, X } from "lucide-react";
import { AutomationConfig, CatchTriageReport } from "../lib/types";
import { api } from "../lib/api";
import { DsDialog } from "./DsPrimitives";

type AutoTab = "routines" | "hunt" | "modes";

export function defaultAutomationConfig(): AutomationConfig {
  return {
    autoPass: false,
    autoPrey: false,
    autoHatchery: false,
    autoTournaments: false,
    autoRaid: false,
    autoBosses: false,
    bossMinLevel: 3100,
    bossTokenReserve: 1,
    autoSacrifice: false,
    sacrificeMaxGrade: 5.0,
    sacrificeRedeemPts: 1000,

    ensureNativeAutos: false,
    hpThreshold: 0.6,
    autoDepotSell: false,
    autoCollectionGrade: false,
    collectionMinGrade: 3.5,
    autoHealCenter: false,
    keepBeastBall: true,

    autoHunt: false,
    huntLevelMargin: 0,
    huntAbovePokemon: 20,
    huntByType: true,
    huntByShinyValue: true,
    huntRetreatDeaths: 3,
    huntOutlandFrom: 150,
    huntOutlandTo: 199,
    economyGoldFloor: 200000,
    autoTeam: false,
    autoTeamMax: 5,
    autoTeamVisitCenter: false,
    autoEvolve: false,
    evolveMinLevel: 20,
    evolveStoneMaxGold: 300000,
    evolveStoneMaxFrac: 0.4,

    autoPokedex: false,
    pokedexMaxMin: 30,
    pokedexPauseOnBoost: true,
    autoTopCatch: false,
    topCatchTarget: 200,
    topCatchMaxHours: 10,
    topCatchMinPerHour: 4,
    topCatchPauseOnBoost: true,

    autoPvpTeam: false,
    trainPvpTeam: false,
    trainPvpTargetLv: 150,
    smartCatchTriage: false,
    triageKeepReserve: 2,
    triageKeepMarket: true,
    triageMarketMinGrade: 3.5,
  };
}

function mergeAutomation(raw?: Partial<AutomationConfig> | null): AutomationConfig {
  const base = defaultAutomationConfig();
  if (!raw) return base;
  return { ...base, ...raw };
}

function extractAutomationFromList(
  list: { id: number; options?: { automation?: Partial<AutomationConfig> } }[] | null | undefined,
  accountId: number
): AutomationConfig {
  const found = Array.isArray(list) ? list.find((a) => a.id === accountId) : undefined;
  return mergeAutomation(found?.options?.automation);
}

function parseIntOr(raw: string, fallback: number, min: number, max: number): number {
  const n = Number(raw);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(min, Math.min(max, Math.round(n)));
}

function parseFloatOr(raw: string, fallback: number, min: number, max: number): number {
  const n = Number(raw);
  if (!Number.isFinite(n)) return fallback;
  return Math.max(min, Math.min(max, n));
}

export function AccountAutomationModal({
  open,
  accountId,
  nick,
  onClose,
  onToast,
}: {
  open: boolean;
  accountId: number;
  nick: string;
  onClose: () => void;
  onToast: (msg: string) => void;
}) {
  const [tab, setTab] = useState<AutoTab>("routines");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [cfg, setCfg] = useState<AutomationConfig>(defaultAutomationConfig());
  const [triagePreview, setTriagePreview] = useState<CatchTriageReport | null>(null);
  const [triageBusy, setTriageBusy] = useState(false);

  useEffect(() => {
    if (!open || !accountId) return;
    let alive = true;
    const load = async () => {
      setLoading(true);
      try {
        const list = await api.listAccounts();
        if (!alive) return;
        const next = extractAutomationFromList(list, accountId);
        setCfg(next);
      } catch (e) {
        if (alive) onToast(`Erro ao carregar automações: ${String(e)}`);
      }
      if (alive) setLoading(false);
    };
    load();
    return () => {
      alive = false;
    };
  }, [open, accountId]);

  const applyFreePreset = () => {
    setCfg({
      ...cfg,
      autoPass: true,
      autoPrey: true,
      autoHatchery: true,
      autoTournaments: true,
      autoHealCenter: true,
      ensureNativeAutos: true,
      keepBeastBall: true,
    });
    onToast("Preset de rotinas grátis aplicado — clique em Salvar.");
  };

  const handleSave = async () => {
    const payload = { ...cfg };
    setSaving(true);
    try {
      await api.updateAccountAutomation(accountId, payload);
      onToast(`${nick}: automações atualizadas ao vivo!`);
      onClose();
    } catch (e) {
      onToast(`Erro ao salvar automações: ${String(e)}`);
    }
    setSaving(false);
  };

  const handlePreviewTriage = async () => {
    const payload = { ...cfg };
    setTriageBusy(true);
    try {
      await api.updateAccountAutomation(accountId, payload);
      const rep = await api.previewCatchTriage(accountId);
      setTriagePreview(rep);
    } catch (e) {
      onToast(`Erro ao simular triagem: ${String(e)}`);
    }
    setTriageBusy(false);
  };

  const handleSyncTeamNow = async () => {
    const payload = { ...cfg };
    try {
      await api.updateAccountAutomation(accountId, payload);
      await api.triggerTeamSync(accountId);
      onToast(`${nick}: sincronizando equipe no Centro → volta p/ hunt em seguida!`);
    } catch (e) {
      onToast(`Erro ao sincronizar equipe: ${String(e)}`);
    }
  };

  return (
    <DsDialog open={open} onClose={onClose} maxWidthClass="max-w-2xl">
      <div className="px-box overflow-hidden">
        <div className="px-4 py-3 border-b border-[var(--border-soft)] flex items-center justify-between gap-2 bg-[var(--panel-alt)]">
          <div className="flex items-center gap-2 min-w-0">
            <Bot className="w-4 h-4 text-[var(--dex-red)] shrink-0" />
            <h3 className="font-bold text-sm text-[var(--ink)] truncate">
              Automações — {nick}
            </h3>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={applyFreePreset}
              className="ds-btn ds-btn-orange ds-btn-sm"
              title="Ativa rotinas diárias grátis sem gastar Gemas/Tokens nem mudar hunt"
            >
              <Sparkles className="w-3.5 h-3.5" /> Preset Grátis
            </button>
            <button
              type="button"
              onClick={onClose}
              className="ds-btn ds-btn-slate ds-btn-sm !px-2"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        </div>

        {/* Tabs */}
        <div className="px-4 pt-3 flex items-center gap-1.5 flex-wrap text-xs">
          <button
            type="button"
            onClick={() => setTab("routines")}
            className={`ds-btn ds-btn-sm ${tab === "routines" ? "ds-btn-red" : "ds-btn-slate"}`}
          >
            <Flame className="w-3.5 h-3.5" /> Rotinas &amp; Endgame
          </button>
          <button
            type="button"
            onClick={() => setTab("hunt")}
            className={`ds-btn ds-btn-sm ${tab === "hunt" ? "ds-btn-red" : "ds-btn-slate"}`}
          >
            <Compass className="w-3.5 h-3.5" /> Auto-Hunt, Equipe &amp; Evolução
          </button>
          <button
            type="button"
            onClick={() => setTab("modes")}
            className={`ds-btn ds-btn-sm ${tab === "modes" ? "ds-btn-red" : "ds-btn-slate"}`}
          >
            <ShieldCheck className="w-3.5 h-3.5" /> Sobrevivência, Dex &amp; Top Catch
          </button>
        </div>

        <div className="p-4 max-h-[65vh] overflow-y-auto space-y-3 text-xs">
          {loading ? (
            <div className="py-10 text-center text-[var(--ink-muted)]">
              Carregando configurações...
            </div>
          ) : tab === "routines" ? (
            <div className="space-y-3">
              <div className="px-inset p-3 grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoPass}
                    onChange={(e) => setCfg({ ...cfg, autoPass: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Passe Diário</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Resgata o passe automaticamente no login e a cada 6h.
                    </span>
                  </span>
                </label>

                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoPrey}
                    onChange={(e) => setCfg({ ...cfg, autoPrey: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Prey (18h BRT)</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Roleta a cartela grátis e escolhe a espécie da hunt atual.
                    </span>
                  </span>
                </label>

                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoHatchery}
                    onChange={(e) => setCfg({ ...cfg, autoHatchery: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Chocadeira</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Coloca Mystery Eggs (P4 → P3 → P2) nos slots livres.
                    </span>
                  </span>
                </label>

                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoTournaments}
                    onChange={(e) => setCfg({ ...cfg, autoTournaments: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Torneios (Camp. &amp; Showdown)</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Inscreve sem senha e monta time por poder na arena (sem AoE).
                    </span>
                  </span>
                </label>
              </div>

              {/* Raid & Bosses */}
              <div className="px-inset p-3 space-y-2.5">
                <div className="font-bold text-[var(--ink)]">Raid Semanal &amp; Bosses</div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoRaid}
                      onChange={(e) => setCfg({ ...cfg, autoRaid: e.target.checked })}
                      className="mt-0.5"
                    />
                    <span>
                      <b>Raid Semanal (1 Token)</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Inscreve entre ter 12h e seg 16h BRT (+20% XP 12h).
                      </span>
                    </span>
                  </label>

                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoBosses}
                      onChange={(e) => setCfg({ ...cfg, autoBosses: e.target.checked })}
                      className="mt-0.5"
                    />
                    <span>
                      <b>Bosses Automáticos (`boss.auto`)</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Ativa no maior boss liberado acima do nível mínimo.
                      </span>
                    </span>
                  </label>
                </div>

                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Nível mín. para Bosses
                    </label>
                    <input
                      type="number"
                      min={1}
                      value={cfg.bossMinLevel}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          bossMinLevel: parseIntOr(e.target.value, 3100, 1, 999999),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Reserva de Boss Tokens
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={cfg.bossTokenReserve}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          bossTokenReserve: parseIntOr(e.target.value, 1, 0, 10000),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                </div>
              </div>

              {/* Sacrifício */}
              <div className="px-inset p-3 space-y-2.5">
                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoSacrifice}
                    onChange={(e) => setCfg({ ...cfg, autoSacrifice: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Sacrifício (+20% XP por 14 dias)</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Sacrifica apenas capturas próprias comuns no Depot (protege shiny, lendário/épico, P4+, Nv≥80, travados, equipe e itens).
                    </span>
                  </span>
                </label>
                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Nota máxima p/ sacrificar
                    </label>
                    <input
                      type="number"
                      step="0.1"
                      min={3.5}
                      max={7}
                      value={cfg.sacrificeMaxGrade}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          sacrificeMaxGrade: parseFloatOr(e.target.value, 5.0, 3.5, 7.0),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Resgatar ao atingir (pts)
                    </label>
                    <input
                      type="number"
                      min={100}
                      max={1000}
                      step={50}
                      value={cfg.sacrificeRedeemPts}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          sacrificeRedeemPts: parseIntOr(e.target.value, 1000, 100, 1000),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                </div>
              </div>
            </div>
          ) : tab === "hunt" ? (
            <div className="space-y-3">
              <div className="px-inset p-3 space-y-2.5">
                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoHunt}
                    onChange={(e) => setCfg({ ...cfg, autoHunt: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Auto-Hunt Inteligente (XP/h medido + Recuo + Outland)</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Mede XP/h real dos 2 degraus de topo (normalizado por boost), aplica histerese e recua ao morrer.
                    </span>
                  </span>
                </label>

                <div className="grid grid-cols-2 gap-2.5">
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.huntByType}
                      onChange={(e) => setCfg({ ...cfg, huntByType: e.target.checked })}
                    />
                    Desempatar por vantagem de tipo
                  </label>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.huntByShinyValue}
                      onChange={(e) => setCfg({ ...cfg, huntByShinyValue: e.target.checked })}
                    />
                    Desempatar por valor do Shiny (Radar)
                  </label>
                </div>

                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Margem de nível
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={cfg.huntLevelMargin}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          huntLevelMargin: parseIntOr(e.target.value, 0, 0, 5000),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Máx acima do Pk
                    </label>
                    <input
                      type="number"
                      min={1}
                      value={cfg.huntAbovePokemon}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          huntAbovePokemon: parseIntOr(e.target.value, 20, 1, 5000),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Mortes p/ recuar
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={20}
                      value={cfg.huntRetreatDeaths}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          huntRetreatDeaths: parseIntOr(e.target.value, 3, 1, 20),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Outland de (Nv)
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={cfg.huntOutlandFrom}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          huntOutlandFrom: parseIntOr(e.target.value, 150, 0, 99999),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Outland até (Nv)
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={cfg.huntOutlandTo}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          huntOutlandTo: parseIntOr(e.target.value, 199, 0, 99999),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Piso economia (ouro)
                    </label>
                    <input
                      type="number"
                      min={0}
                      step={10000}
                      value={cfg.economyGoldFloor}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          economyGoldFloor: parseIntOr(e.target.value, 200000, 0, 999999999),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                </div>
              </div>

              {/* Equipe & Evolução */}
              <div className="px-inset p-3 space-y-2.5">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoTeam}
                      onChange={(e) => setCfg({ ...cfg, autoTeam: e.target.checked })}
                      className="mt-0.5"
                    />
                    <span>
                      <b>Auto-Equipe &amp; Ativo</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Mantém o mais forte (não-shiny) como ativo e gerencia slots no Centro.
                      </span>
                    </span>
                  </label>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Máx Pokémons na equipe (1–5)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={5}
                      value={cfg.autoTeamMax}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          autoTeamMax: parseIntOr(e.target.value, 5, 1, 5),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                </div>

                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoTeamVisitCenter}
                      onChange={(e) =>
                        setCfg({ ...cfg, autoTeamVisitCenter: e.target.checked })
                      }
                      className="mt-0.5"
                    />
                    <span>
                      <b>Ir ao Centro automaticamente p/ trocar equipe</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Quando surgir upgrade no Depot, espera sair de combate, vai ao Centro, troca os slots e volta p/ hunt (cooldown 10 min).
                      </span>
                    </span>
                  </label>
                  <button
                    type="button"
                    onClick={handleSyncTeamNow}
                    className="ds-btn ds-btn-orange ds-btn-sm shrink-0"
                    title="Salva e agenda um pit-stop imediato no Centro para puxar os melhores Pokémon do Depot e voltar pra hunt"
                  >
                    Trocar Equipe Agora
                  </button>
                </div>

                <div className="pt-2 border-t border-[var(--border-soft)] space-y-2">
                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoEvolve}
                      onChange={(e) => setCfg({ ...cfg, autoEvolve: e.target.checked })}
                      className="mt-0.5"
                    />
                    <span>
                      <b>Auto-Evolução (inclui ramificadas + compra pedra em ouro)</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Usa pedra da mochila ou cota/compra 1 pedra em ouro no Mercado dentro do teto.
                      </span>
                    </span>
                  </label>
                  <div className="grid grid-cols-3 gap-2">
                    <div>
                      <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                        Nível mín. evolução
                      </label>
                      <input
                        type="number"
                        min={1}
                        value={cfg.evolveMinLevel}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            evolveMinLevel: parseIntOr(e.target.value, 20, 1, 99999),
                          })
                        }
                        className="ds-input w-full px-2 py-1.5 font-mono-num"
                      />
                    </div>
                    <div>
                      <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                        Teto pedra (ouro)
                      </label>
                      <input
                        type="number"
                        min={1000}
                        step={10000}
                        value={cfg.evolveStoneMaxGold}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            evolveStoneMaxGold: parseIntOr(e.target.value, 300000, 1000, 999999999),
                          })
                        }
                        className="ds-input w-full px-2 py-1.5 font-mono-num"
                      />
                    </div>
                    <div>
                      <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                        Máx % do ouro
                      </label>
                      <input
                        type="number"
                        min={5}
                        max={100}
                        value={Math.round(cfg.evolveStoneMaxFrac * 100)}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            evolveStoneMaxFrac: parseFloatOr(e.target.value, 40, 5, 100) / 100,
                          })
                        }
                        className="ds-input w-full px-2 py-1.5 font-mono-num"
                      />
                    </div>
                  </div>
                </div>
              </div>

              {/* Caçador de Time PvP & Triagem Inteligente */}
              <div className="px-inset p-3 space-y-2.5 border border-amber-500/30">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div className="font-bold text-[var(--ink)] flex items-center gap-1.5">
                    <Swords className="w-3.5 h-3.5 text-[var(--dex-red)]" />
                    Caçador de Time PvP &amp; Triagem de Capturas
                  </div>
                  <button
                    type="button"
                    disabled={triageBusy}
                    onClick={handlePreviewTriage}
                    className="ds-btn ds-btn-blue ds-btn-sm"
                    title="Salva as regras acima e mostra exatamente quem fica pro PvP, quem fica pro Mercado e quem seria vendido ao NPC"
                  >
                    <Eye className="w-3.5 h-3.5" />
                    {triageBusy ? "Analisando..." : "Simular Triagem"}
                  </button>
                </div>

                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.smartCatchTriage}
                    onChange={(e) => setCfg({ ...cfg, smartCatchTriage: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Triagem Inteligente de Capturas (PvP + Mercado / NPC)</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Projeta a evolução final no Nv 150 de cada captura: guarda se melhorar seu Top 5 PvP (+ reservas); se já tiver melhor, guarda p/ Mercado/Auto-Venda (se nota ≥ mín.) ou vende direto ao NPC. Nunca vende shiny, lendário/épico, P4+, Nv≥80, equipe ou travados.
                    </span>
                  </span>
                </label>

                <div className="grid grid-cols-3 gap-2 items-end">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Reservas extras PvP
                    </label>
                    <input
                      type="number"
                      min={0}
                      max={20}
                      value={cfg.triageKeepReserve}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          triageKeepReserve: parseIntOr(e.target.value, 2, 0, 20),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Nota mín. p/ Mercado
                    </label>
                    <input
                      type="number"
                      step="0.1"
                      min={1}
                      max={7}
                      value={cfg.triageMarketMinGrade}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          triageMarketMinGrade: parseFloatOr(e.target.value, 3.5, 1, 7),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)] pb-1.5">
                    <input
                      type="checkbox"
                      checked={cfg.triageKeepMarket}
                      onChange={(e) => setCfg({ ...cfg, triageKeepMarket: e.target.checked })}
                    />
                    Guardar extras bons p/ Loja
                  </label>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1.5 border-t border-[var(--border-soft)]">
                  <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoPvpTeam}
                      onChange={(e) => setCfg({ ...cfg, autoPvpTeam: e.target.checked })}
                      className="mt-0.5"
                    />
                    <span>
                      <b>Auto-Salvar Time PvP + 30 Casas</b>
                      <span className="block text-[11px] text-[var(--ink-muted)]">
                        Atualiza o time PvP (máx 1×/h) quando o poder melhorar ≥5%, com posicionamento tático.
                      </span>
                    </span>
                  </label>

                  <div className="space-y-1.5">
                    <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                      <input
                        type="checkbox"
                        checked={cfg.trainPvpTeam}
                        onChange={(e) => setCfg({ ...cfg, trainPvpTeam: e.target.checked })}
                        className="mt-0.5"
                      />
                      <span>
                        <b>Upar os 5 do Time PvP</b>
                        <span className="block text-[11px] text-[var(--ink-muted)]">
                          Rotaciona como ativo quem estiver abaixo da meta de nível.
                        </span>
                      </span>
                    </label>
                    <div className="flex items-center gap-2 pl-5">
                      <span className="text-[11px] text-[var(--ink-muted)]">Nível alvo:</span>
                      <input
                        type="number"
                        min={20}
                        max={5000}
                        value={cfg.trainPvpTargetLv}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            trainPvpTargetLv: parseIntOr(e.target.value, 150, 20, 5000),
                          })
                        }
                        className="ds-input w-24 px-2 py-1 font-mono-num"
                      />
                    </div>
                  </div>
                </div>

                {triagePreview && (
                  <div className="rounded-lg bg-[var(--panel-bg)] border border-[var(--border-mid)] p-2.5 space-y-1.5 text-[11px]">
                    <div className="flex items-center justify-between flex-wrap gap-2 font-mono-num">
                      <span className="font-bold text-[var(--ink)]">
                        Prévia ({triagePreview.totalPokemons} na caixa · corte PvP: {triagePreview.cutoffPower})
                      </span>
                      <span className="text-[var(--ink-accent-green)] font-bold">
                        PvP: {triagePreview.keepPvp.length}
                      </span>
                      <span className="text-[var(--ink-accent-sky)] font-bold">
                        Mercado: {triagePreview.keepMarket.length}
                      </span>
                      <span className="text-[var(--ink-accent-amber)] font-bold">
                        Vender NPC: {triagePreview.sellNpc.length}
                      </span>
                      <span className="text-[var(--ink-muted)]">
                        Protegidos: {triagePreview.protectedCount}
                      </span>
                    </div>
                    {triagePreview.keepPvp.length > 0 && (
                      <div className="text-[var(--ink-muted)]">
                        <b className="text-[var(--ink)]">Core PvP:</b>{" "}
                        {triagePreview.keepPvp
                          .map((x) => `${x.name}→${x.finalSpecies} (Pwr ${x.projectedPower})`)
                          .join(" · ")}
                      </div>
                    )}
                    {triagePreview.sellNpc.length > 0 && (
                      <div className="text-[var(--ink-accent-amber)]">
                        <b>Venderia ao NPC:</b>{" "}
                        {triagePreview.sellNpc
                          .slice(0, 8)
                          .map((x) => `${x.name} Nv${x.level} (N${x.grade})`)
                          .join(", ")}
                        {triagePreview.sellNpc.length > 8
                          ? ` +${triagePreview.sellNpc.length - 8} mais`
                          : ""}
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              {/* Sobrevivência & Nativos */}
              <div className="px-inset p-3 space-y-2.5">
                <div className="font-bold text-[var(--ink)]">Automações Nativas &amp; Sobrevivência</div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.ensureNativeAutos}
                      onChange={(e) => setCfg({ ...cfg, ensureNativeAutos: e.target.checked })}
                    />
                    Garantir automações nativas (revive/poção/VIP)
                  </label>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoHealCenter}
                      onChange={(e) => setCfg({ ...cfg, autoHealCenter: e.target.checked })}
                    />
                    Curar no Centro se time inteiro cair
                  </label>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoDepotSell}
                      onChange={(e) => setCfg({ ...cfg, autoDepotSell: e.target.checked })}
                    />
                    Ligar Auto-Venda do Depot (nativa)
                  </label>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.autoCollectionGrade}
                      onChange={(e) => setCfg({ ...cfg, autoCollectionGrade: e.target.checked })}
                    />
                    Ligar Auto-Coleção por nota
                  </label>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                    <input
                      type="checkbox"
                      checked={cfg.keepBeastBall}
                      onChange={(e) => setCfg({ ...cfg, keepBeastBall: e.target.checked })}
                    />
                    Guardar Beast Ball no farm VIP comum
                  </label>
                </div>

                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      HP Limiar Poção (%)
                    </label>
                    <input
                      type="number"
                      min={10}
                      max={95}
                      value={Math.round(cfg.hpThreshold * 100)}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          hpThreshold: parseFloatOr(e.target.value, 60, 10, 95) / 100,
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Nota mín. Auto-Coleção
                    </label>
                    <input
                      type="number"
                      step="0.1"
                      min={1}
                      max={7}
                      value={cfg.collectionMinGrade}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          collectionMinGrade: parseFloatOr(e.target.value, 3.5, 1, 7),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                </div>
              </div>

              {/* Pokédex */}
              <div className="px-inset p-3 space-y-2">
                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoPokedex}
                    onChange={(e) => setCfg({ ...cfg, autoPokedex: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Modo Completar Pokédex</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Sai da hunt de XP atrás das espécies que faltam (prioridade sobre Top Catch).
                    </span>
                  </span>
                </label>
                <div className="grid grid-cols-2 gap-2.5 items-end">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Timeout por espécie (min)
                    </label>
                    <input
                      type="number"
                      min={5}
                      max={240}
                      value={cfg.pokedexMaxMin}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          pokedexMaxMin: parseIntOr(e.target.value, 30, 5, 240),
                        })
                      }
                      className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                    />
                  </div>
                  <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)] pb-1.5">
                    <input
                      type="checkbox"
                      checked={cfg.pokedexPauseOnBoost}
                      onChange={(e) =>
                        setCfg({ ...cfg, pokedexPauseOnBoost: e.target.checked })
                      }
                    />
                    Pausar durante XP Boost
                  </label>
                </div>
              </div>

              {/* Top Catch */}
              <div className="px-inset p-3 space-y-2">
                <label className="flex items-start gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.autoTopCatch}
                    onChange={(e) => setCfg({ ...cfg, autoTopCatch: e.target.checked })}
                    className="mt-0.5"
                  />
                  <span>
                    <b>Modo Top Catch Semanal</b>
                    <span className="block text-[11px] text-[var(--ink-muted)]">
                      Vai atrás de espécies novas na semana para bater os marcos de Lure/Boost.
                    </span>
                  </span>
                </label>
                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Meta espécies
                    </label>
                    <input
                      type="number"
                      min={20}
                      max={1000}
                      value={cfg.topCatchTarget}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          topCatchTarget: parseIntOr(e.target.value, 200, 20, 1000),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Máx horas/sem
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={100}
                      value={cfg.topCatchMaxHours}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          topCatchMaxHours: parseIntOr(e.target.value, 10, 1, 100),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                  <div>
                    <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                      Mín. esp./hora
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={60}
                      value={cfg.topCatchMinPerHour}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          topCatchMinPerHour: parseIntOr(e.target.value, 4, 1, 60),
                        })
                      }
                      className="ds-input w-full px-2 py-1.5 font-mono-num"
                    />
                  </div>
                </div>
                <label className="flex items-center gap-2 cursor-pointer text-[var(--ink)]">
                  <input
                    type="checkbox"
                    checked={cfg.topCatchPauseOnBoost}
                    onChange={(e) =>
                      setCfg({ ...cfg, topCatchPauseOnBoost: e.target.checked })
                    }
                  />
                  Pausar Top Catch durante XP Boost
                </label>
              </div>
            </div>
          )}
        </div>

        <div className="px-4 py-3 border-t border-[var(--border-soft)] flex items-center justify-end gap-2 bg-[var(--panel-alt)]">
          <button
            type="button"
            disabled={saving}
            onClick={onClose}
            className="ds-btn ds-btn-slate ds-btn-sm"
          >
            Cancelar
          </button>
          <button
            type="button"
            disabled={saving || loading}
            onClick={handleSave}
            className="ds-btn ds-btn-green ds-btn-sm"
          >
            <Save className="w-3.5 h-3.5" />
            {saving ? "Salvando..." : "Salvar ao Vivo"}
          </button>
        </div>
      </div>
    </DsDialog>
  );
}
