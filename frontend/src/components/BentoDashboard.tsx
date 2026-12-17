import { useEffect, useState } from "react";
import { Popover, PopoverButton, PopoverPanel } from "@headlessui/react";
import {
  Bot,
  Coins,
  Gem,
  Gift,
  PauseCircle,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
} from "lucide-react";
import {
  AccountRecord,
  AccountTelemetry,
  AutomationConfig,
  BALL_OPTIONS,
  CatchTriageReport,
  GlobalSettings,
  POTION_OPTIONS,
  PokemonSummary,
  ballIcon,
  fmtCompact,
  fmtDuration,
  potionIcon,
} from "../lib/types";
import { api } from "../lib/api";
import { ItemSprite, PokemonSprite } from "./PokemonSprite";
import { HintBadge } from "./DsPrimitives";
import { AccountAutomationModal, defaultAutomationConfig } from "./AccountAutomationModal";

const STATE_META: Record<
  string,
  { label: string; dotClass: string; textClass: string; hint: string }
> = {
  ONLINE: {
    label: "ONLINE",
    dotClass: "bg-[var(--ok)] animate-ds-led",
    textClass: "text-[var(--bento-accent-ink)]",
    hint: "Conta conectada ao servidor do PokéIdle e recebendo telemetria em tempo real.",
  },
  CONNECTING: {
    label: "CONECTANDO",
    dotClass: "bg-[var(--warn)] animate-pulse",
    textClass: "text-[var(--warn-ink)]",
    hint: "Estabelecendo conexão WebSocket com o servidor.",
  },
  AUTHENTICATING: {
    label: "AUTENTICANDO",
    dotClass: "bg-[var(--bento-accent)] animate-pulse",
    textClass: "text-[var(--bento-accent-ink)]",
    hint: "Validando token e carregando dados da conta.",
  },
  PAUSED_COOLDOWN: {
    label: "COOLDOWN 4001",
    dotClass: "bg-[var(--warn)]",
    textClass: "text-[var(--warn-ink)]",
    hint: "Outro login foi detectado na conta. O bot aguarda automaticamente para não derrubar sua sessão.",
  },
  BLOCKED: {
    label: "AÇÃO NECESSÁRIA",
    dotClass: "bg-[var(--danger)]",
    textClass: "text-[var(--danger-ink)]",
    hint: "Token expirado ou erro de proxy. Verifique a conta na aba Sistema.",
  },
  DISCONNECTED: {
    label: "OFFLINE",
    dotClass: "bg-[var(--ink-subtle)]",
    textClass: "text-[var(--ink-subtle)]",
    hint: "Conta desconectada. Clique em Reconectar ou verifique se está ativada em Sistema.",
  },
};

const MAX_HISTORY_POINTS = 40;

function mergeAutomation(raw?: Partial<AutomationConfig> | null): AutomationConfig {
  const base = defaultAutomationConfig();
  if (!raw) return base;
  return { ...base, ...raw };
}

function buildAutomationMap(
  list: AccountRecord[] | null | undefined
): Record<number, AutomationConfig> {
  const out: Record<number, AutomationConfig> = {};
  if (!Array.isArray(list)) return out;
  for (const acc of list) {
    out[acc.id] = mergeAutomation(acc.options?.automation);
  }
  return out;
}

function setAutomationForId(
  prev: Record<number, AutomationConfig>,
  id: number,
  cfg: AutomationConfig
): Record<number, AutomationConfig> {
  const next: Record<number, AutomationConfig> = { ...prev };
  next[id] = cfg;
  return next;
}

function appendXpHistory(
  prev: Record<number, number[]>,
  accounts: AccountTelemetry[]
): Record<number, number[]> {
  let changed = false;
  const next: Record<number, number[]> = { ...prev };
  for (const acc of accounts) {
    if (acc.state !== "ONLINE") continue;
    const rate = Math.max(0, Math.round(acc.hunt.xpPerHour || 0));
    const cur = next[acc.id] || [];
    const last = cur.length > 0 ? cur[cur.length - 1] : -1;
    if (cur.length === 0 || rate !== last || cur.length < 2) {
      const updated = [...cur, rate];
      next[acc.id] =
        updated.length > MAX_HISTORY_POINTS
          ? updated.slice(updated.length - MAX_HISTORY_POINTS)
          : updated;
      changed = true;
    }
  }
  return changed ? next : prev;
}

function buildSparklinePaths(points: number[]): { line: string; area: string; maxVal: number } {
  if (points.length < 2) {
    return { line: "", area: "", maxVal: 0 };
  }
  let maxVal = 1;
  let minVal = points[0];
  for (const v of points) {
    if (v > maxVal) maxVal = v;
    if (v < minVal) minVal = v;
  }
  const span = Math.max(1, maxVal - minVal);
  const padMin = Math.max(0, minVal - span * 0.15);
  const padMax = maxVal + span * 0.12;
  const denom = Math.max(1, padMax - padMin);

  const w = 360;
  const h = 56;
  const coords: string[] = [];
  for (let i = 0; i < points.length; i++) {
    const x = (i / (points.length - 1)) * w;
    const norm = (points[i] - padMin) / denom;
    const y = h - 5 - norm * (h - 12);
    coords.push(`${x.toFixed(1)},${y.toFixed(1)}`);
  }
  const line = `M${coords.join(" L")}`;
  const area = `${line} L${w},${h} L0,${h} Z`;
  return { line, area, maxVal };
}

function describeManualPause(acc: AccountTelemetry, nowMs: number): string {
  const mp = acc.manualPause;
  if (!mp || !mp.anyActive) return "";
  const parts: string[] = [];
  if (mp.huntPaused) {
    parts.push(mp.huntSlug ? `Hunt (${mp.huntSlug})` : "Hunt");
  }
  if (mp.teamUntilMs && mp.teamUntilMs > nowMs) {
    parts.push("Time");
  }
  if (mp.centerUntilMs && mp.centerUntilMs > nowMs) {
    parts.push("Centro");
  }
  if (mp.autoUntilMs && mp.autoUntilMs > nowMs) {
    parts.push("Autos");
  }
  return parts.join(" · ");
}

function resolvePartyList(acc: AccountTelemetry): PokemonSummary[] {
  if (acc.team && acc.team.length > 0) return acc.team;
  if (acc.activePokemon) return [acc.activePokemon];
  return [];
}

function formatUsdOrbs(orbs: number): string {
  return (orbs * 0.009).toFixed(2);
}

function formatAutoHuntLabel(acc: AccountTelemetry): string {
  const mode = acc.routines?.autoHuntMode;
  if (mode === "outland") return "Auto-Hunt Outland";
  if (mode === "pokedex") return "Auto-Hunt Pokédex";
  if (mode === "topcatch") return "Auto-Hunt Top Catch";
  if (mode === "economy") return "Auto-Hunt Economia";
  if (mode === "best_xp") return "Auto-Hunt XP";
  if (acc.hunt.isOutland) return `Outland T${acc.hunt.outlandTier}`;
  return "Hunt manual";
}

function buildFreeRoutinesToggle(cfg: AutomationConfig, nextVal: boolean): AutomationConfig {
  return {
    ...cfg,
    autoPass: nextVal,
    autoPrey: nextVal,
    autoHatchery: nextVal,
    autoTournaments: nextVal,
    autoRaid: nextVal,
  };
}

function buildSafePreset(cfg: AutomationConfig): AutomationConfig {
  return {
    ...cfg,
    autoPass: true,
    autoPrey: true,
    autoHatchery: true,
    autoTournaments: true,
    autoRaid: true,
    autoHealCenter: true,
    ensureNativeAutos: true,
    keepBeastBall: true,
    smartCatchTriage: true,
    triageKeepMarket: true,
    autoPvpTeam: true,
  };
}

function resolvePartyStatusTag(member: PokemonSummary, hpPct: number): string {
  if (member.active) return "ATIVO";
  if (member.hp <= 0) return "DESMAIADO";
  if (hpPct <= 25) return "BAIXO HP";
  return "PRONTO";
}

function resolveHpFillClass(hpPct: number): string {
  if (hpPct > 50) return "hex-hp-high";
  if (hpPct > 25) return "hex-hp-mid";
  return "hex-hp-low";
}

export function BentoDashboard({
  accounts,
  bridgePort,
  serverTimeMs,
  settings,
  onToast,
  onNavigate,
  onOpenDeck,
  onReorderAccounts,
}: {
  accounts: AccountTelemetry[];
  bridgePort: number;
  serverTimeMs: number;
  settings: GlobalSettings;
  onToast: (msg: string) => void;
  onNavigate: (workspace: "mercado" | "pvp" | "social" | "sistema") => void;
  onOpenDeck: () => void;
  onReorderAccounts: (orderedIds: number[]) => void;
}) {
  const [selectedId, setSelectedId] = useState<number>(0);
  const [dragId, setDragId] = useState<number | null>(null);
  const [autoByAccount, setAutoByAccount] = useState<Record<number, AutomationConfig>>({});
  const [savingAutoKey, setSavingAutoKey] = useState<string | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [xpHistory, setXpHistory] = useState<Record<number, number[]>>({});
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [triageReport, setTriageReport] = useState<CatchTriageReport | null>(null);
  const [triageLoading, setTriageLoading] = useState(false);

  const accountIdsKey = accounts.map((a) => a.id).join(",");

  useEffect(() => {
    let active = true;
    const loadAutos = async () => {
      try {
        const list = await api.listAccounts();
        if (!active) return;
        setAutoByAccount(buildAutomationMap(list));
      } catch {
        // Ignore transient startup errors
      }
    };
    loadAutos();
    return () => {
      active = false;
    };
  }, [accountIdsKey]);

  const telemetryTickKey = accounts
    .map((a) => `${a.id}:${a.state}:${Math.round(a.hunt.xpPerHour || 0)}:${a.hunt.kills}`)
    .join("|");

  useEffect(() => {
    if (accounts.length === 0) return;
    setXpHistory((prev) => appendXpHistory(prev, accounts));
  }, [telemetryTickKey]);

  const selectedAcc =
    accounts.find((a) => a.id === selectedId) || (accounts.length > 0 ? accounts[0] : null);
  const activeSelectedId = selectedAcc ? selectedAcc.id : 0;

  useEffect(() => {
    setTriageReport(null);
  }, [activeSelectedId]);

  const reloadSelectedAutomation = async (accountId: number) => {
    try {
      const list = await api.listAccounts();
      const map = buildAutomationMap(list);
      const found = map[accountId];
      if (found) {
        setAutoByAccount((prev) => setAutomationForId(prev, accountId, found));
      }
    } catch {
      // Ignore
    }
  };

  const persistAutomation = async (
    accountId: number,
    nextCfg: AutomationConfig,
    keyLabel: string,
    toastMsg: string
  ) => {
    setSavingAutoKey(keyLabel);
    setAutoByAccount((prev) => setAutomationForId(prev, accountId, nextCfg));
    try {
      await api.updateAccountAutomation(accountId, nextCfg);
      onToast(toastMsg);
    } catch (e) {
      onToast(`Erro ao salvar automação: ${String(e)}`);
      await reloadSelectedAutomation(accountId);
    }
    setSavingAutoKey(null);
  };

  const handleToggleGame = async (acc: AccountTelemetry) => {
    setBusyAction("game");
    const isAttached = acc.bridgeAttached;
    try {
      if (isAttached) {
        await api.closeGameWindow(acc.id);
        onToast(`Janela de ${acc.nick} fechada.`);
      } else {
        await api.openGameWindow(acc.id);
        onToast(`Abrindo jogo de ${acc.nick}...`);
      }
    } catch (e) {
      onToast(`Erro ao alternar janela do jogo: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleRestart = async (acc: AccountTelemetry) => {
    setBusyAction("restart");
    try {
      await api.restartAccount(acc.id);
      onToast(`Reconectando ${acc.nick}...`);
    } catch (e) {
      onToast(`Erro ao reconectar: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleResetSession = async (acc: AccountTelemetry) => {
    setBusyAction("reset");
    try {
      await api.resetSession(acc.id);
      onToast(`Sessão de ${acc.nick} zerada.`);
    } catch (e) {
      onToast(`Erro ao zerar sessão: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleClaimPass = async (acc: AccountTelemetry) => {
    setBusyAction("pass");
    try {
      await api.claimPass(acc.id);
      onToast(`Passe diário resgatado em ${acc.nick}!`);
    } catch (e) {
      onToast(`Erro ao resgatar passe: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleClearPause = async (acc: AccountTelemetry) => {
    setBusyAction("unpause");
    try {
      await api.clearManualPause(acc.id, "all");
      onToast(`Automações retomadas em ${acc.nick}!`);
    } catch (e) {
      onToast(`Erro ao retomar automações: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleSyncCenter = async (acc: AccountTelemetry) => {
    setBusyAction("center");
    try {
      await api.triggerTeamSync(acc.id);
      onToast(
        `Pit-stop no Centro agendado para ${acc.nick}: troca o time e volta para a hunt.`
      );
    } catch (e) {
      onToast(`Erro no pit-stop do Centro: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleSwitchActivePokemon = async (acc: AccountTelemetry, member: PokemonSummary) => {
    if (acc.state !== "ONLINE") return;
    if (member.active || member.hp <= 0) return;
    setBusyAction(`pk-${member.id}`);
    try {
      await api.setActivePokemon(acc.id, member.id);
      onToast(`${member.name} agora é o Pokémon ativo de ${acc.nick}.`);
    } catch (e) {
      onToast(`Não foi possível trocar para ${member.name}: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handleEquipItem = async (
    acc: AccountTelemetry,
    kind: "potion" | "ball",
    itemId: number,
    itemName: string
  ) => {
    setBusyAction(`equip-${kind}`);
    try {
      await api.equipItem(acc.id, kind, itemId);
      onToast(`${itemName} equipada em ${acc.nick}.`);
    } catch (e) {
      onToast(`Erro ao equipar item: ${String(e)}`);
    }
    setBusyAction(null);
  };

  const handlePreviewTriage = async (acc: AccountTelemetry) => {
    setTriageLoading(true);
    try {
      const rep = await api.previewCatchTriage(acc.id);
      setTriageReport(rep);
    } catch (e) {
      onToast(`Erro ao simular triagem: ${String(e)}`);
    }
    setTriageLoading(false);
  };

  const handleDropAccount = (targetId: number) => {
    if (dragId == null || dragId === targetId) return;
    const ids = accounts.map((a) => a.id);
    const fromIdx = ids.indexOf(dragId);
    const toIdx = ids.indexOf(targetId);
    if (fromIdx < 0 || toIdx < 0) return;
    ids.splice(fromIdx, 1);
    ids.splice(toIdx, 0, dragId);
    setDragId(null);
    onReorderAccounts(ids);
  };

  // Empty Onboarding State
  if (!selectedAcc) {
    return (
      <div className="unova-panel p-8 max-w-2xl mx-auto mt-6 text-center space-y-5 animate-ds-card">
        <div className="mx-auto unova-brand-hex !w-14 !h-12">
          <span className="!text-lg">P</span>
        </div>
        <div className="space-y-1.5">
          <h2 className="text-lg font-extrabold ds-text text-[var(--ink)]">
            Bem-vindo ao PokeMngr
          </h2>
          <p className="text-xs text-[var(--ink-muted)] max-w-md mx-auto leading-relaxed">
            Conecte até 4 contas do PokéIdle para acompanhar XP/h, trocar seus 5 Pokémon com 1
            clique, automatizar hunts, triagem PvP e o sniper de shinies.
          </p>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5 text-left">
          <div className="px-inset p-3 space-y-1">
            <div className="text-[11px] font-bold text-[var(--bento-accent-ink)]">
              1. Importe sua conta
            </div>
            <p className="text-[11px] text-[var(--ink-muted)] leading-snug">
              Use o bookmarklet na aba Sistema para copiar seu token em 1 clique.
            </p>
          </div>
          <div className="px-inset p-3 space-y-1">
            <div className="text-[11px] font-bold text-[var(--ok-ink)]">
              2. Clique na ★ (Preset Grátis)
            </div>
            <p className="text-[11px] text-[var(--ink-muted)] leading-snug">
              Liga Passe, Prey, Chocadeira, Torneios, Raid e Triagem PvP sem gastar ouro.
            </p>
          </div>
          <div className="px-inset p-3 space-y-1">
            <div className="text-[11px] font-bold text-[var(--ink-accent-amber)]">
              3. Controle em 1 clique
            </div>
            <p className="text-[11px] text-[var(--ink-muted)] leading-snug">
              Clique nos Pokémon para trocar o ativo ou nas barras para ligar/desligar o bot.
            </p>
          </div>
        </div>

        <button
          type="button"
          onClick={() => onNavigate("sistema")}
          className="hex-nav-chip is-active mx-auto"
        >
          <span className="ds-text">
            <Plus className="w-3.5 h-3.5" />
            Adicionar minha primeira conta
          </span>
        </button>
      </div>
    );
  }

  // Fleet totals
  let onlineCount = 0;
  let totalXpHour = 0;
  let totalGoldHour = 0;
  let totalGold = 0;
  let totalOrbs = 0;
  let totalKillsHour = 0;
  let totalShiniesSeen = 0;
  let pendingPassCount = 0;

  for (const a of accounts) {
    if (a.state === "ONLINE") {
      onlineCount++;
      totalXpHour += a.hunt.xpPerHour || 0;
      totalGoldHour += a.hunt.goldPerHour || 0;
      totalKillsHour += a.hunt.killsPerHour || 0;
      if (a.pass.canClaim) pendingPassCount++;
    }
    totalGold += a.gold || 0;
    totalOrbs += a.orbs || 0;
    totalShiniesSeen += a.session.shiniesSeen || 0;
  }

  const selMeta = STATE_META[selectedAcc.state] || STATE_META.DISCONNECTED;
  const selAuto = autoByAccount[selectedAcc.id] || defaultAutomationConfig();
  const selParty = resolvePartyList(selectedAcc);
  const selHistory = xpHistory[selectedAcc.id] || [];
  const spark = buildSparklinePaths(selHistory);
  const pauseDesc = describeManualPause(selectedAcc, serverTimeMs);
  const freeRoutinesOn =
    selAuto.autoPass ||
    selAuto.autoPrey ||
    selAuto.autoHatchery ||
    selAuto.autoTournaments ||
    selAuto.autoRaid;
  const trainAndCenterOn = selAuto.trainPvpTeam || selAuto.autoTeamVisitCenter;

  const sniperLabel =
    settings.shinySniperMode === "buy"
      ? "Sniper: Comprando"
      : settings.shinySniperMode === "observe"
      ? "Sniper: Sombra"
      : "Sniper: OFF";

  const sacrificeBuffRemain =
    selectedAcc.routines?.sacrificeBuffMs && selectedAcc.routines.sacrificeBuffMs > serverTimeMs
      ? fmtDuration((selectedAcc.routines.sacrificeBuffMs - serverTimeMs) / 1000)
      : null;

  const isOnline = selectedAcc.state === "ONLINE";

  return (
    <div className="space-y-3 animate-ds-tab">
      {/* ROW 1 — FLEET KPI HEX STRIP */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5">
        <div className="unova-panel px-3.5 py-2.5 flex flex-col gap-0.5">
          <div className="flex items-center justify-between gap-2 text-[10.5px] font-semibold text-[var(--ink-subtle)]">
            <span className="inline-flex items-center gap-1.5">
              Contas Online
              <HintBadge text="Total de contas conectadas agora no PokéIdle (máximo de 4 contas simultâneas)." />
            </span>
            <span className="font-mono-num text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)]">
              {onlineCount === accounts.length ? "100%" : `${accounts.length - onlineCount} off`}
            </span>
          </div>
          <div className="font-mono-num text-lg font-extrabold ds-text text-[var(--ink)]">
            {onlineCount} / {accounts.length}
          </div>
          <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
            {pendingPassCount > 0
              ? `${pendingPassCount} passe(s) prontos p/ resgatar`
              : `${fmtCompact(totalKillsHour)} kills/h somados`}
          </div>
        </div>

        <div className="unova-panel px-3.5 py-2.5 flex flex-col gap-0.5">
          <div className="flex items-center justify-between gap-2 text-[10.5px] font-semibold text-[var(--ink-subtle)]">
            <span className="inline-flex items-center gap-1.5">
              Frota XP/h
              <HintBadge text="Soma da taxa de XP por hora de todas as contas online no momento." />
            </span>
            <span className="font-mono-num text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)]">
              AO VIVO
            </span>
          </div>
          <div className="font-mono-num text-lg font-extrabold ds-text text-[var(--ink)]">
            {fmtCompact(totalXpHour)}/h
          </div>
          <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
            {totalShiniesSeen > 0
              ? `${totalShiniesSeen} shiny(s) vistos nesta sessão`
              : "Selecione uma conta abaixo para operar"}
          </div>
        </div>

        <div className="unova-panel px-3.5 py-2.5 flex flex-col gap-0.5">
          <div className="flex items-center justify-between gap-2 text-[10.5px] font-semibold text-[var(--ink-subtle)]">
            <span className="inline-flex items-center gap-1.5">
              Ouro / hora
              <HintBadge text="Ganho estimado de ouro por hora somando todas as contas em hunt." />
            </span>
            <span className="font-mono-num text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)]">
              {fmtCompact(totalGold)} cx
            </span>
          </div>
          <div className="font-mono-num text-lg font-extrabold ds-text text-[var(--ink)]">
            {fmtCompact(totalGoldHour)}/h
          </div>
          <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
            <Coins className="w-3 h-3 inline mr-1 text-[var(--ink-accent-amber)]" />
            Total em caixa nas contas
          </div>
        </div>

        <div className="unova-panel px-3.5 py-2.5 flex flex-col gap-0.5">
          <div className="flex items-center justify-between gap-2 text-[10.5px] font-semibold text-[var(--ink-subtle)]">
            <span className="inline-flex items-center gap-1.5">
              Gemas (Orbs)
              <HintBadge text="Total de Orbs em todas as contas com conversão aproximada para USD (1 Orb ≈ $0,009)." />
            </span>
            <span className="font-mono-num text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)]">
              ≈ ${formatUsdOrbs(totalOrbs)}
            </span>
          </div>
          <div className="font-mono-num text-lg font-extrabold ds-text text-[var(--ink)]">
            {totalOrbs.toLocaleString("pt-BR")}
          </div>
          <div className="text-[10.5px] text-[var(--ink-muted)] truncate">{sniperLabel}</div>
        </div>
      </div>

      {/* ROW 2 — MULTI-ACCOUNT CHAMFERED B2W2 SELECTOR BAR */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between gap-2 px-1">
          <div className="inline-flex items-center gap-1.5 text-[11px] font-bold text-[var(--ink)] ds-text">
            <span>Contas Ativas</span>
            <HintBadge text="Clique em uma conta para gerenciar os 5 Pokémon e as automações abaixo. Arraste para reordenar." />
          </div>
          {accounts.length < 4 ? (
            <button
              type="button"
              onClick={() => onNavigate("sistema")}
              className="text-[11px] font-bold text-[var(--bento-accent-ink)] hover:underline inline-flex items-center gap-1 cursor-pointer ds-text"
            >
              <Plus className="w-3 h-3" />
              Adicionar conta ({accounts.length}/4)
            </button>
          ) : null}
        </div>

        <div
          className={`grid gap-2.5 ${
            accounts.length === 1
              ? "grid-cols-1"
              : accounts.length === 2
              ? "grid-cols-1 md:grid-cols-2"
              : accounts.length === 3
              ? "grid-cols-1 md:grid-cols-3"
              : "grid-cols-1 sm:grid-cols-2 xl:grid-cols-4"
          }`}
        >
          {accounts.map((acc) => {
            const isSelected = acc.id === selectedAcc.id;
            const meta = STATE_META[acc.state] || STATE_META.DISCONNECTED;
            const paused = Boolean(acc.manualPause?.anyActive);
            return (
              <button
                key={acc.id}
                type="button"
                draggable
                onDragStart={() => setDragId(acc.id)}
                onDragOver={(e) => e.preventDefault()}
                onDrop={() => handleDropAccount(acc.id)}
                onClick={() => setSelectedId(acc.id)}
                className={`hex-acc-wrap ${isSelected ? "is-selected" : ""}`}
              >
                <div className="hex-acc-inner">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className="relative shrink-0">
                      {acc.activePokemon ? (
                        <PokemonSprite
                          looktype={acc.activePokemon.looktype}
                          shiny={acc.activePokemon.shiny}
                          size={34}
                          bridgePort={bridgePort}
                        />
                      ) : (
                        <div className="w-8 h-8 rounded-lg bg-black/25 flex items-center justify-center">
                          <Bot className="w-4 h-4 text-[var(--ink-subtle)]" />
                        </div>
                      )}
                      <span
                        className={`w-2.5 h-2.5 rounded-full border-2 border-[var(--hex-bar-deep)] absolute -bottom-0.5 -right-0.5 ${meta.dotClass}`}
                      />
                    </div>
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="font-extrabold text-[13px] ds-text truncate">
                          {acc.nick}
                        </span>
                        <span className="font-mono-num text-[10px] font-bold px-1.5 py-0.5 rounded bg-black/30 text-[var(--ink-muted)] shrink-0">
                          LV {acc.level}
                        </span>
                      </div>
                      <div className="text-[11px] text-[var(--ink-muted)] truncate mt-0.5">
                        {acc.hunt.name || "Sem hunt"} · {formatAutoHuntLabel(acc)}
                      </div>
                    </div>
                  </div>

                  <div className="text-right font-mono-num shrink-0">
                    <div className="text-[12px] font-extrabold ds-text">
                      {acc.state === "ONLINE"
                        ? `${fmtCompact(acc.hunt.xpPerHour)}/h`
                        : meta.label}
                    </div>
                    <div
                      className={`text-[10px] font-bold mt-0.5 ${
                        paused ? "text-[var(--warn-ink)]" : meta.textClass
                      }`}
                    >
                      {paused ? "PAUSA MANUAL" : meta.label}
                    </div>
                  </div>
                </div>
              </button>
            );
          })}
        </div>
      </div>

      {/* CONTEXTUAL BANNERS */}
      {selectedAcc.manualPause?.anyActive ? (
        <div className="unova-panel border-[var(--warn)]/60 px-4 py-2.5 flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2.5 min-w-0">
            <PauseCircle className="w-4 h-4 text-[var(--warn-ink)] shrink-0" />
            <div className="text-xs text-[var(--ink)]">
              <span className="font-extrabold text-[var(--warn-ink)]">
                Pausa seletiva em {selectedAcc.nick}:
              </span>{" "}
              você clicou manualmente no Deck ({pauseDesc}). O bot pausou só essas áreas para não
              brigar com você.
            </div>
          </div>
          <button
            type="button"
            disabled={busyAction === "unpause"}
            onClick={() => handleClearPause(selectedAcc)}
            className="ds-btn ds-btn-orange ds-btn-sm shrink-0"
          >
            Devolver ao Bot
          </button>
        </div>
      ) : null}

      {selectedAcc.state === "BLOCKED" || selectedAcc.state === "PAUSED_COOLDOWN" ? (
        <div className="unova-panel border-[var(--danger)]/60 px-4 py-2.5 flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2.5 min-w-0">
            <ShieldAlert className="w-4 h-4 text-[var(--danger-ink)] shrink-0" />
            <div className="text-xs text-[var(--ink)]">
              <span className="font-extrabold text-[var(--danger-ink)]">{selMeta.label}:</span>{" "}
              {selectedAcc.block?.detail || selectedAcc.lastReason || selMeta.hint}
            </div>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={busyAction === "restart"}
              onClick={() => handleRestart(selectedAcc)}
              className="ds-btn ds-btn-red ds-btn-sm"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              Reconectar
            </button>
            <button
              type="button"
              onClick={() => onNavigate("sistema")}
              className="ds-btn ds-btn-slate ds-btn-sm"
            >
              Sistema
            </button>
          </div>
        </div>
      ) : null}

      {/* ROW 3 — AUTHENTIC GEN 5 B2W2 2-COLUMN SPLIT */}
      <div className="grid grid-cols-1 lg:grid-cols-[minmax(0,1.08fr)_minmax(0,0.96fr)] gap-4 items-start">
        {/* LEFT COLUMN: INTERLOCKING HEX PARTY 5/5 + QUICK EQUIP + SESSION CHART */}
        <div className="space-y-3 min-w-0">
          {/* Section Hex Title Cap + Flanking PC (Center Pit-Stop) Hex Button */}
          <div className="flex items-center gap-2">
            <div className="hex-title-cap">
              <div className="hex-title-in ds-text">
                <span className="truncate">
                  EQUIPE ATIVA · {selectedAcc.nick} ({selParty.length}/5)
                </span>
                <HintBadge text="Estes são os até 5 Pokémon carregados na conta. Clique em qualquer Pokémon vivo para torná-lo ativo na hunt. O botão PC ao lado faz um pit-stop rápido no Centro Pokémon para atualizar o time." />
              </div>
            </div>
            <button
              type="button"
              disabled={!isOnline || busyAction === "center"}
              onClick={() => handleSyncCenter(selectedAcc)}
              title="Pit-stop no Centro Pokémon: sai brevemente da hunt, aplica seu melhor time configurado e volta automaticamente para a hunt."
              className="hex-icon-btn"
            >
              <span className="ds-text">{busyAction === "center" ? "..." : "PC"}</span>
            </button>
          </div>

          {/* 5 Interlocking Hex Party Rows */}
          <div className="space-y-1.5">
            {[0, 1, 2, 3, 4].map((slotIdx) => {
              const member = selParty[slotIdx];
              if (!member) {
                return (
                  <div
                    key={`empty-${slotIdx}`}
                    className="hex-party-row opacity-50"
                    title="Slot vazio na equipe desta conta"
                  >
                    <div className="hex-pk-cell-outer">
                      <div className="hex-pk-cell-inner">
                        <span className="font-mono-num text-[11px] font-bold text-[var(--ink-subtle)]">
                          #{slotIdx + 1}
                        </span>
                      </div>
                    </div>
                    <div className="hex-pk-bar-outer">
                      <div className="hex-pk-bar-inner">
                        <div className="flex items-center justify-between">
                          <span className="text-xs font-bold text-[var(--ink-subtle)]">
                            Slot vazio
                          </span>
                          <span className="font-mono-num text-[9.5px] text-[var(--ink-subtle)]">
                            DISPONÍVEL
                          </span>
                        </div>
                        <div className="flex items-center gap-2">
                          <span className="font-mono-num text-[9.5px] font-black text-[var(--ink-subtle)]">
                            HP
                          </span>
                          <div className="hex-hp-track" />
                          <span className="font-mono-num text-[10px] text-[var(--ink-subtle)] w-8 text-right">
                            —
                          </span>
                        </div>
                      </div>
                    </div>
                  </div>
                );
              }

              const isAct = Boolean(member.active);
              const fainted = member.hp <= 0;
              const hpPct =
                member.maxHp > 0
                  ? Math.min(100, Math.max(0, Math.round((member.hp / member.maxHp) * 100)))
                  : 0;
              const statusTag = resolvePartyStatusTag(member, hpPct);
              const hpFillClass = resolveHpFillClass(hpPct);
              const canSwitch = isOnline && !isAct && !fainted;

              return (
                <button
                  key={member.id}
                  type="button"
                  disabled={!canSwitch || busyAction === `pk-${member.id}`}
                  onClick={() => handleSwitchActivePokemon(selectedAcc, member)}
                  title={
                    isAct
                      ? `${member.name} (Nv ${member.level}) — Ativo na hunt agora`
                      : fainted
                      ? `${member.name} está desmaiado (0 HP)`
                      : `Clique para colocar ${member.name} (Nv ${member.level}) como ativo na hunt`
                  }
                  className={`hex-party-row ${isAct ? "is-active" : ""} ${
                    canSwitch ? "cursor-pointer" : fainted ? "opacity-55 cursor-not-allowed" : "cursor-default"
                  }`}
                >
                  <div className="hex-pk-cell-outer">
                    <div className="hex-pk-cell-inner">
                      <PokemonSprite
                        looktype={member.looktype}
                        shiny={member.shiny}
                        size={40}
                        bridgePort={bridgePort}
                        className={isAct ? "animate-ds-idle" : ""}
                      />
                      {member.shiny ? (
                        <Sparkles className="w-3 h-3 text-[#fde047] absolute top-1 right-2.5 animate-ds-shiny" />
                      ) : null}
                    </div>
                  </div>

                  <div className="hex-pk-bar-outer">
                    <div className="hex-pk-bar-inner">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2 min-w-0">
                          <span className="font-extrabold text-[12.5px] ds-text truncate">
                            {member.name}
                          </span>
                          <span className="font-mono-num text-[11px] font-extrabold text-[var(--ink-muted)] shrink-0">
                            LVL {member.level}
                          </span>
                        </div>
                        <span
                          className={`font-mono-num text-[9.5px] font-extrabold px-2 py-0.5 rounded shrink-0 border ${
                            isAct
                              ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                              : fainted
                              ? "bg-[var(--danger-soft)] text-[var(--danger-ink)] border-[var(--danger)]/40"
                              : "bg-black/35 text-[var(--ink-muted)] border-white/20"
                          }`}
                        >
                          {statusTag}
                        </span>
                      </div>

                      <div className="flex items-center gap-2">
                        <span className="font-mono-num text-[10px] font-black text-[#fde047] tracking-wider">
                          HP
                        </span>
                        <div className="hex-hp-track">
                          <div
                            className={`hex-hp-fill ${hpFillClass}`}
                            style={{ width: `${hpPct}%` }}
                          />
                        </div>
                        <span className="font-mono-num text-[10px] font-bold text-[var(--ink-muted)] w-8 text-right">
                          {hpPct}%
                        </span>
                      </div>
                    </div>
                  </div>
                </button>
              );
            })}
          </div>

          {/* Quick Equip Strip (Potion + Pokéball) */}
          <div className="unova-panel px-3 py-2 flex items-center justify-between gap-2 flex-wrap">
            <div className="flex items-center gap-2 flex-wrap">
              <Popover className="relative">
                <PopoverButton
                  disabled={!isOnline || busyAction === "equip-potion"}
                  title={
                    selectedAcc.equippedPotion
                      ? `${selectedAcc.equippedPotion.name} (${selectedAcc.equippedPotion.stock}x) — Clique para trocar a poção equipada`
                      : "Clique para trocar a poção equipada nesta conta"
                  }
                  className="equip-keycap px-2.5 py-1 flex items-center gap-2 text-left cursor-pointer disabled:opacity-50"
                >
                  {selectedAcc.equippedPotion ? (
                    <ItemSprite icon={potionIcon(selectedAcc.equippedPotion.id)} size={18} />
                  ) : null}
                  <div className="leading-tight">
                    <div className="text-[9.5px] text-[var(--ink-subtle)]">Poção</div>
                    <div className="font-mono-num text-[11px] font-extrabold text-[var(--ink)]">
                      {selectedAcc.equippedPotion
                        ? `${selectedAcc.equippedPotion.stock}x`
                        : "Nenhuma"}
                    </div>
                  </div>
                </PopoverButton>
                <PopoverPanel
                  anchor="bottom start"
                  className="z-40 mt-1.5 w-64 rounded-xl border border-[var(--border-dark)] bg-[var(--panel-bg)] p-1.5 shadow-xl"
                >
                  {({ close }) => (
                    <div className="space-y-0.5">
                      <div className="px-2 py-1 flex items-center justify-between text-[10px] font-bold text-[var(--ink-subtle)]">
                        <span>Equipar poção</span>
                        <span>Preço NPC</span>
                      </div>
                      {POTION_OPTIONS.map((p) => {
                        const isSelected = selectedAcc.equippedPotion?.id === p.id;
                        return (
                          <button
                            key={p.id}
                            type="button"
                            onClick={() => {
                              handleEquipItem(selectedAcc, "potion", p.id, p.name);
                              close();
                            }}
                            className={`w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg text-xs border transition cursor-pointer ${
                              isSelected
                                ? "bg-[var(--row-active-bg)] border-[var(--row-active-border)] text-[var(--row-active-ink)] font-bold"
                                : "border-transparent text-[var(--ink)] hover:bg-[var(--panel-deep)]"
                            }`}
                          >
                            <span className="flex items-center gap-2 min-w-0">
                              <span className="font-mono-num text-[10px] text-[var(--ink-subtle)] w-4 shrink-0">
                                #{p.rank}
                              </span>
                              <ItemSprite icon={p.icon} size={16} />
                              <span className="truncate">{p.name}</span>
                            </span>
                            <span className="font-mono-num text-[10.5px] font-bold text-[var(--ink-accent-amber)] shrink-0">
                              {p.priceLabel}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </PopoverPanel>
              </Popover>

              <Popover className="relative">
                <PopoverButton
                  disabled={!isOnline || busyAction === "equip-ball"}
                  title={
                    selectedAcc.equippedBall
                      ? `${selectedAcc.equippedBall.name} (${selectedAcc.equippedBall.stock}x) — Clique para trocar a Pokébola equipada`
                      : "Clique para trocar a Pokébola equipada nesta conta"
                  }
                  className="equip-keycap px-2.5 py-1 flex items-center gap-2 text-left cursor-pointer disabled:opacity-50"
                >
                  {selectedAcc.equippedBall ? (
                    <ItemSprite icon={ballIcon(selectedAcc.equippedBall.id)} size={18} />
                  ) : null}
                  <div className="leading-tight">
                    <div className="text-[9.5px] text-[var(--ink-subtle)]">Pokébola</div>
                    <div className="font-mono-num text-[11px] font-extrabold text-[var(--ink)]">
                      {selectedAcc.equippedBall
                        ? `${selectedAcc.equippedBall.stock}x`
                        : "Nenhuma"}
                    </div>
                  </div>
                </PopoverButton>
                <PopoverPanel
                  anchor="bottom start"
                  className="z-40 mt-1.5 w-64 rounded-xl border border-[var(--border-dark)] bg-[var(--panel-bg)] p-1.5 shadow-xl"
                >
                  {({ close }) => (
                    <div className="space-y-0.5">
                      <div className="px-2 py-1 flex items-center justify-between text-[10px] font-bold text-[var(--ink-subtle)]">
                        <span>Equipar Pokébola</span>
                        <span>Preço NPC</span>
                      </div>
                      {BALL_OPTIONS.map((b) => {
                        const isSelected = selectedAcc.equippedBall?.id === b.id;
                        return (
                          <button
                            key={b.id}
                            type="button"
                            onClick={() => {
                              handleEquipItem(selectedAcc, "ball", b.id, b.name);
                              close();
                            }}
                            className={`w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg text-xs border transition cursor-pointer ${
                              isSelected
                                ? "bg-[var(--row-active-bg)] border-[var(--row-active-border)] text-[var(--row-active-ink)] font-bold"
                                : "border-transparent text-[var(--ink)] hover:bg-[var(--panel-deep)]"
                            }`}
                          >
                            <span className="flex items-center gap-2 min-w-0">
                              <span className="font-mono-num text-[10px] text-[var(--ink-subtle)] w-4 shrink-0">
                                #{b.rank}
                              </span>
                              <ItemSprite icon={b.icon} size={16} />
                              <span className="truncate">{b.name}</span>
                            </span>
                            <span className="font-mono-num text-[10.5px] font-bold text-[var(--ink-accent-amber)] shrink-0">
                              {b.priceLabel}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </PopoverPanel>
              </Popover>
            </div>

            <span className="text-[10.5px] text-[var(--ink-muted)]">
              Clique na Poção/Bola para trocar · Clique no Pokémon para ativar
            </span>
          </div>

          {/* Session Sparkline + 4 Routines */}
          <div className="unova-panel p-3.5 space-y-2.5">
            <div className="flex items-center justify-between gap-2 flex-wrap">
              <div className="inline-flex items-center gap-1.5 text-xs font-extrabold ds-text">
                <span>Rendimento da Sessão</span>
                <HintBadge text="Curva de XP/h coletada ao vivo enquanto o app está aberto, mais o status das rotinas automáticas." />
              </div>
              <div className="flex items-center gap-2">
                <span className="font-mono-num text-[10.5px] text-[var(--ink-muted)]">
                  {fmtCompact(selectedAcc.hunt.xpPerHour)} XP/h ·{" "}
                  {fmtCompact(selectedAcc.hunt.killsPerHour)} kills/h ·{" "}
                  {fmtDuration(selectedAcc.hunt.elapsedSec)}
                </span>
                <button
                  type="button"
                  disabled={busyAction === "reset"}
                  onClick={() => handleResetSession(selectedAcc)}
                  title="Zerar contadores da sessão atual"
                  className="text-[10.5px] font-bold text-[var(--bento-accent-ink)] hover:underline inline-flex items-center gap-1 cursor-pointer"
                >
                  <RotateCcw className="w-3 h-3" />
                  Zerar
                </button>
              </div>
            </div>

            <div className="h-[58px] w-full rounded-lg bg-black/20 border border-[var(--border-soft)] px-2 py-1 flex items-center justify-center">
              {spark.line ? (
                <svg
                  viewBox="0 0 360 56"
                  preserveAspectRatio="none"
                  className="w-full h-full block"
                  aria-label="Curva de XP por hora"
                >
                  <defs>
                    <linearGradient id="unovaSparkGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--bento-accent)" stopOpacity="0.4" />
                      <stop offset="100%" stopColor="var(--bento-accent)" stopOpacity="0" />
                    </linearGradient>
                  </defs>
                  <path d={spark.area} fill="url(#unovaSparkGrad)" />
                  <path
                    d={spark.line}
                    fill="none"
                    stroke="var(--bento-accent)"
                    strokeWidth="2.2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </svg>
              ) : (
                <span className="text-[11px] text-[var(--ink-muted)] text-center">
                  {isOnline
                    ? "Coletando amostras ao vivo — a curva de XP/h aparece conforme os combates avançam."
                    : "Conecte a conta para acompanhar a curva de XP/h."}
                </span>
              )}
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
              <div
                title="Missão diária de Prey (reseta às 18h BRT)."
                className="px-inset px-2.5 py-1.5"
              >
                <span className="block text-[9.5px] text-[var(--ink-subtle)]">Prey 18h</span>
                <strong className="font-mono-num text-[11px] text-[var(--ink)] truncate block">
                  {selectedAcc.routines?.preySpecies || (selAuto.autoPrey ? "Aguardando" : "Manual")}
                </strong>
              </div>

              <div
                title="Altar de Sacrifício: acumula pontos para buff de +20% XP."
                className="px-inset px-2.5 py-1.5"
              >
                <span className="block text-[9.5px] text-[var(--ink-subtle)]">Altar XP</span>
                <strong
                  className={`font-mono-num text-[11px] truncate block ${
                    sacrificeBuffRemain ? "text-[var(--ok-ink)]" : "text-[var(--ink)]"
                  }`}
                >
                  {sacrificeBuffRemain
                    ? `+20% (${sacrificeBuffRemain})`
                    : `${selectedAcc.routines?.sacrificePts || 0} pts`}
                </strong>
              </div>

              <div
                title="Ovos na chocadeira automática."
                className="px-inset px-2.5 py-1.5"
              >
                <span className="block text-[9.5px] text-[var(--ink-subtle)]">Chocadeira</span>
                <strong className="font-mono-num text-[11px] text-[var(--ink)] truncate block">
                  {selectedAcc.routines?.hatchingCount || 0} /{" "}
                  {selectedAcc.routines?.hatchingMax || 0} ovos
                </strong>
              </div>

              <div
                title="Raid semanal (terça 12h até segunda 16h BRT) ou Boss automático."
                className="px-inset px-2.5 py-1.5"
              >
                <span className="block text-[9.5px] text-[var(--ink-subtle)]">Raid / Boss</span>
                <strong className="font-mono-num text-[11px] text-[var(--ink)] truncate block">
                  {selectedAcc.routines?.bossAutoActive
                    ? `Boss: ${selectedAcc.routines.bossAutoKey || "ON"}`
                    : selectedAcc.routines?.raidStatus || (selAuto.autoRaid ? "Ativa" : "Inativa")}
                </strong>
              </div>
            </div>
          </div>
        </div>

        {/* RIGHT COLUMN: B2W2 BAG-STYLE LUMINOUS AUTOMATIONS + WALLET + HEX COMMAND DOCK */}
        <div className="space-y-3 min-w-0">
          {/* BAG-Style Hex Header flanked by Preset (★) and Advanced (⚙) */}
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={savingAutoKey !== null}
              onClick={() =>
                persistAutomation(
                  selectedAcc.id,
                  buildSafePreset(selAuto),
                  "preset",
                  `Preset grátis aplicado em ${selectedAcc.nick}!`
                )
              }
              title="Aplicar Preset Grátis: liga Passe, Prey, Chocadeira, Torneios, Raid, Centro e Triagem PvP sem gastar ouro nem Orbs."
              className="hex-icon-btn"
            >
              <span>
                <Sparkles className="w-3.5 h-3.5 text-[#fde047]" />
              </span>
            </button>

            <div className="hex-title-cap">
              <div className="hex-title-in ds-text">
                <span>AUTOMAÇÕES</span>
                <HintBadge text="Clique em qualquer barra abaixo para ligar ou desligar na hora. ★ aplica o Preset Grátis seguro; ⚙ abre os ajustes avançados (níveis, Outland, Pokédex e Top Catch)." />
              </div>
            </div>

            <button
              type="button"
              onClick={() => setAdvancedOpen(true)}
              title="Abrir configurações avançadas (limites de nível, Outland, Bosses, Pokédex e Top Catch)"
              className="hex-icon-btn"
            >
              <span>
                <SlidersHorizontal className="w-3.5 h-3.5" />
              </span>
            </button>
          </div>

          {/* 6 Luminous Chamfered Bag-Style Automation Toggle Bars */}
          <div className="space-y-1.5">
            <button
              type="button"
              aria-pressed={selAuto.autoHunt}
              disabled={savingAutoKey === "autoHunt"}
              onClick={() => {
                const next = !selAuto.autoHunt;
                persistAutomation(
                  selectedAcc.id,
                  { ...selAuto, autoHunt: next },
                  "autoHunt",
                  next ? "Auto-Hunt inteligente ligado." : "Auto-Hunt desligado."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">Auto-Hunt Inteligente</div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Mede XP/h real, aproveita Outland e recua se morrer
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    selAuto.autoHunt
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {selAuto.autoHunt ? "ON" : "OFF"}
                </span>
              </div>
            </button>

            <button
              type="button"
              aria-pressed={selAuto.smartCatchTriage}
              disabled={savingAutoKey === "smartCatchTriage"}
              onClick={() => {
                const next = !selAuto.smartCatchTriage;
                persistAutomation(
                  selectedAcc.id,
                  {
                    ...selAuto,
                    smartCatchTriage: next,
                    autoPvpTeam: next ? true : selAuto.autoPvpTeam,
                  },
                  "smartCatchTriage",
                  next ? "Triagem PvP + Mercado ligada." : "Triagem inteligente desligada."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">Triagem PvP + Mercado</div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Projeta Nv 150, guarda nota ≥ {selAuto.triageMarketMinGrade.toFixed(1)} e vende fracos
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    selAuto.smartCatchTriage
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {selAuto.smartCatchTriage ? "ON" : "OFF"}
                </span>
              </div>
            </button>

            <button
              type="button"
              aria-pressed={trainAndCenterOn}
              disabled={savingAutoKey === "trainPvp"}
              onClick={() => {
                const next = !trainAndCenterOn;
                persistAutomation(
                  selectedAcc.id,
                  {
                    ...selAuto,
                    trainPvpTeam: next,
                    autoTeamVisitCenter: next,
                    autoTeam: next ? true : selAuto.autoTeam,
                    autoPvpTeam: next ? true : selAuto.autoPvpTeam,
                  },
                  "trainPvp",
                  next
                    ? "Treino do Time PvP + pit-stop no Centro ligados."
                    : "Treino do Time PvP desligado."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">
                    Upar Time PvP + Centro
                  </div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Treina os 5 até Nv {selAuto.trainPvpTargetLv} e faz pit-stop automático
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    trainAndCenterOn
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {trainAndCenterOn ? "ON" : "OFF"}
                </span>
              </div>
            </button>

            <button
              type="button"
              aria-pressed={selAuto.autoEvolve}
              disabled={savingAutoKey === "autoEvolve"}
              onClick={() => {
                const next = !selAuto.autoEvolve;
                persistAutomation(
                  selectedAcc.id,
                  { ...selAuto, autoEvolve: next },
                  "autoEvolve",
                  next ? "Auto-Evolução ligada." : "Auto-Evolução desligada."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">Auto-Evolução (Ouro)</div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Evolui equipe (ramificadas) até teto {fmtCompact(selAuto.evolveStoneMaxGold)}
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    selAuto.autoEvolve
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {selAuto.autoEvolve ? "ON" : "OFF"}
                </span>
              </div>
            </button>

            <button
              type="button"
              aria-pressed={freeRoutinesOn}
              disabled={savingAutoKey === "freeRoutines"}
              onClick={() => {
                const next = !freeRoutinesOn;
                persistAutomation(
                  selectedAcc.id,
                  buildFreeRoutinesToggle(selAuto, next),
                  "freeRoutines",
                  next ? "Rotinas grátis diárias ligadas." : "Rotinas grátis desligadas."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">
                    Rotinas Grátis Diárias
                  </div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Passe, Prey 18h, Chocadeira, Torneios e Raid semanal
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    freeRoutinesOn
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {freeRoutinesOn ? "ON" : "OFF"}
                </span>
              </div>
            </button>

            <button
              type="button"
              aria-pressed={selAuto.autoSacrifice}
              disabled={savingAutoKey === "autoSacrifice"}
              onClick={() => {
                const next = !selAuto.autoSacrifice;
                persistAutomation(
                  selectedAcc.id,
                  { ...selAuto, autoSacrifice: next },
                  "autoSacrifice",
                  next ? "Auto-Sacrifício (+20% XP) ligado." : "Auto-Sacrifício desligado."
                );
              }}
              className="hex-bag-item"
            >
              <div className="hex-bag-item-in">
                <div className="min-w-0">
                  <div className="font-extrabold text-[12.5px] ds-text">
                    Auto-Sacrifício (+20% XP)
                  </div>
                  <div className="text-[10.5px] text-[var(--ink-muted)] truncate">
                    Sacrifica comuns seguras até nota {selAuto.sacrificeMaxGrade.toFixed(1)} (nunca shinies)
                  </div>
                </div>
                <span
                  className={`font-mono-num text-[10px] font-extrabold px-2.5 py-0.5 rounded-full shrink-0 border ${
                    selAuto.autoSacrifice
                      ? "bg-[var(--bento-accent)] text-[var(--bento-on-accent)] border-white"
                      : "bg-black/40 text-[var(--ink-subtle)] border-white/15"
                  }`}
                >
                  {selAuto.autoSacrifice ? "ON" : "OFF"}
                </span>
              </div>
            </button>
          </div>

          {/* Inline Triage Simulation Preview (shown after clicking TRIAGEM hex button) */}
          {triageReport ? (
            <div className="unova-panel p-3 space-y-1.5">
              <div className="flex items-center justify-between text-[11px] font-bold">
                <span>Simulação de Triagem ({selectedAcc.nick})</span>
                <button
                  type="button"
                  onClick={() => setTriageReport(null)}
                  className="text-[10px] text-[var(--ink-subtle)] hover:text-[var(--ink)] cursor-pointer"
                >
                  Fechar
                </button>
              </div>
              <div className="grid grid-cols-3 gap-2 text-center">
                <div className="px-inset py-1.5">
                  <div className="font-mono-num text-sm font-extrabold text-[var(--ok-ink)]">
                    {triageReport.keepPvp.length}
                  </div>
                  <div className="text-[9.5px] text-[var(--ink-muted)]">Guardar PvP</div>
                </div>
                <div className="px-inset py-1.5">
                  <div className="font-mono-num text-sm font-extrabold text-[var(--bento-accent-ink)]">
                    {triageReport.keepMarket.length}
                  </div>
                  <div className="text-[9.5px] text-[var(--ink-muted)]">Mercado</div>
                </div>
                <div className="px-inset py-1.5">
                  <div className="font-mono-num text-sm font-extrabold text-[var(--ink-accent-amber)]">
                    {triageReport.sellNpc.length}
                  </div>
                  <div className="text-[9.5px] text-[var(--ink-muted)]">Vender NPC</div>
                </div>
              </div>
            </div>
          ) : null}

          {/* Wallet Strip */}
          <div className="unova-panel p-3.5 space-y-2.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-extrabold ds-text">
                Carteira · {selectedAcc.nick}
              </span>
              <button
                type="button"
                disabled={busyAction === "restart"}
                onClick={() => handleRestart(selectedAcc)}
                title="Reiniciar conexão WebSocket desta conta"
                className="text-[10.5px] font-bold text-[var(--bento-accent-ink)] hover:underline inline-flex items-center gap-1 cursor-pointer"
              >
                <RefreshCw className="w-3 h-3" />
                Reconectar
              </button>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <div className="text-[10px] text-[var(--ink-subtle)]">Ouro em caixa</div>
                <div className="font-mono-num text-base font-extrabold ds-text">
                  {fmtCompact(selectedAcc.gold)}
                </div>
                <div className="font-mono-num text-[10px] text-[var(--ink-muted)]">
                  +{fmtCompact(selectedAcc.hunt.goldPerHour)}/h · {selectedAcc.pokemonCount} Pokémon
                </div>
              </div>

              <div>
                <div className="text-[10px] text-[var(--ink-subtle)]">Gemas (Orbs)</div>
                <div className="font-mono-num text-base font-extrabold ds-text inline-flex items-center gap-1">
                  <Gem className="w-3.5 h-3.5 text-[var(--bento-accent-ink)]" />
                  {selectedAcc.orbs.toLocaleString("pt-BR")}
                </div>
                <div className="font-mono-num text-[10px] text-[var(--ink-muted)]">
                  ≈ US$ {formatUsdOrbs(selectedAcc.orbs)} · Dex {selectedAcc.pokedexCount}
                </div>
              </div>
            </div>

            {selectedAcc.pass.canClaim ? (
              <div className="px-inset px-3 py-2 flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-[11px] font-bold text-[var(--ink)]">
                  <Gift className="w-3.5 h-3.5 text-[var(--ok-ink)] shrink-0" />
                  <span>Recompensa do Passe disponível!</span>
                </div>
                <button
                  type="button"
                  disabled={busyAction === "pass"}
                  onClick={() => handleClaimPass(selectedAcc)}
                  className="ds-btn ds-btn-green ds-btn-sm shrink-0"
                >
                  Resgatar
                </button>
              </div>
            ) : null}
          </div>

          {/* B2W2 Bottom Hex Command Dock */}
          <div className="flex items-center gap-1.5" aria-label="Comandos rápidos">
            <button
              type="button"
              disabled={busyAction === "game"}
              onClick={() => handleToggleGame(selectedAcc)}
              title={
                selectedAcc.bridgeAttached
                  ? "Fechar a janela visual do jogo desta conta"
                  : "Abrir o jogo oficial no Deck Visual conectado ao bot"
              }
              className="hex-dock-btn is-hot"
            >
              <span className="ds-text">
                {selectedAcc.bridgeAttached ? "FECHAR" : "DECK"}
                <em className="not-italic font-mono-num text-[8.5px] text-[var(--bento-accent-ink)]">
                  {selectedAcc.bridgeAttached ? "JANELA" : "AO VIVO"}
                </em>
              </span>
            </button>

            <button
              type="button"
              onClick={() => onNavigate("pvp")}
              title="Abrir Arena PvP e montar o melhor time projetado no Nv 150"
              className="hex-dock-btn"
            >
              <span className="ds-text">
                PVP
                <em className="not-italic font-mono-num text-[8.5px] text-[var(--bento-accent-ink)]">
                  30 CASAS
                </em>
              </span>
            </button>

            <button
              type="button"
              disabled={!isOnline || triageLoading}
              onClick={() => handlePreviewTriage(selectedAcc)}
              title="Simula sem vender nada o que a Triagem guardaria para PvP, Mercado ou venderia no NPC"
              className="hex-dock-btn"
            >
              <span className="ds-text">
                {triageLoading ? "..." : "TRIAGEM"}
                <em className="not-italic font-mono-num text-[8.5px] text-[var(--bento-accent-ink)]">
                  SIMULAR
                </em>
              </span>
            </button>

            <button
              type="button"
              onClick={() => onNavigate("mercado")}
              title="Abrir Mercado, Radar de Preços e Sniper de Shinies"
              className="hex-dock-btn"
            >
              <span className="ds-text">
                SNIPER
                <em className="not-italic font-mono-num text-[8.5px] text-[var(--bento-accent-ink)]">
                  RADAR
                </em>
              </span>
            </button>
          </div>

          {selectedAcc.bridgeAttached ? (
            <button
              type="button"
              onClick={onOpenDeck}
              className="w-full text-center text-[11px] font-bold text-[var(--ink-muted)] hover:text-[var(--ink)] cursor-pointer ds-text"
            >
              Ver todas as janelas abertas no Deck Visual →
            </button>
          ) : (
            <div className="text-center text-[10.5px] text-[var(--ink-muted)] ds-text">
              Clique nas barras acima para ligar/desligar o bot na hora · ★ liga o Preset Grátis
            </div>
          )}
        </div>
      </div>

      {/* ADVANCED AUTOMATION MODAL (ON DEMAND VIA ⚙) */}
      <AccountAutomationModal
        open={advancedOpen}
        accountId={selectedAcc.id}
        nick={selectedAcc.nick}
        onClose={() => {
          setAdvancedOpen(false);
          reloadSelectedAutomation(selectedAcc.id);
        }}
        onToast={onToast}
      />
    </div>
  );
}
