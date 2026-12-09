import React, { useEffect, useState } from "react";
import { Popover, PopoverButton, PopoverPanel } from "@headlessui/react";
import {
  Backpack,
  Eye,
  EyeOff,
  Gift,
  LayoutDashboard,
  Map as MapIcon,
  MessageSquare,
  MonitorPlay,
  Palette,
  Radio,
  Settings,
  Store,
  Swords,
  Ticket,
} from "lucide-react";
import { api } from "./lib/api";
import {
  ExternalTheme,
  GlobalSettings,
  TelemetrySnapshot,
  fmtBytes,
} from "./lib/types";
import { BentoDashboard } from "./components/BentoDashboard";
import { DeckView } from "./components/DeckView";
import { MapaView } from "./components/MapaView";
import { InventoryView } from "./components/InventoryView";
import { MarketView } from "./components/MarketView";
import { PvpView } from "./components/PvpView";
import { PassView } from "./components/PassView";
import { LivesView } from "./components/LivesView";
import { ChatView } from "./components/ChatView";
import { SettingsView } from "./components/SettingsView";
import { UpdateBanner } from "./components/UpdateCard";
import { DsToast } from "./components/DsPrimitives";

type WorkspaceId = "dashboard" | "mercado" | "pvp" | "social" | "sistema";
type DashboardSubTab = "overview" | "deck" | "mapa" | "inventario" | "passe";
type SocialSubTab = "lives" | "chat";
type DsTheme = "unova" | "cgear" | "crimson" | "cobalt" | "noctalia";

const WORKSPACES: {
  id: WorkspaceId;
  label: string;
  hint: string;
  icon: typeof LayoutDashboard;
}[] = [
  {
    id: "dashboard",
    label: "Dashboard",
    hint: "Visão geral Unova Hex com contas, equipe 5/5, automações ao vivo, Deck Visual, Mapa, Inventário e Passe.",
    icon: LayoutDashboard,
  },
  {
    id: "mercado",
    label: "Mercado",
    hint: "Preços, vitrine, Radar, Sniper de Shinies e auto-venda.",
    icon: Store,
  },
  {
    id: "pvp",
    label: "PvP",
    hint: "Editor de time nas 30 casas, sugestão automática no Nv 150, liga e ranking.",
    icon: Swords,
  },
  {
    id: "social",
    label: "Social",
    hint: "Central de Lives (Twitch/Kick) e Chat do jogo.",
    icon: Radio,
  },
  {
    id: "sistema",
    label: "Sistema",
    hint: "Contas, tokens, proxies, alertas Discord/ntfy, Keep-Awake e atualizações.",
    icon: Settings,
  },
];

const DASHBOARD_SUBTABS: {
  id: DashboardSubTab;
  label: string;
  hint: string;
  icon: typeof LayoutDashboard;
}[] = [
  {
    id: "overview",
    label: "Visão Geral",
    hint: "Painel principal Unova Hex com contas, equipe 5/5 e barras de automação ao vivo.",
    icon: LayoutDashboard,
  },
  {
    id: "deck",
    label: "Deck Visual",
    hint: "Janelas oficiais do jogo rodando ao vivo pelo Bridge sem derrubar o bot.",
    icon: MonitorPlay,
  },
  {
    id: "mapa",
    label: "Mapa / Hunts",
    hint: "Lista completa de hunts, Outland e seleção manual quando quiser.",
    icon: MapIcon,
  },
  {
    id: "inventario",
    label: "Inventário & Box",
    hint: "Itens da mochila, avaliação de estoque e todos os Pokémon do PC Box.",
    icon: Backpack,
  },
  {
    id: "passe",
    label: "Passe 30d",
    hint: "Trilha diária do Passe de Batalha e resgate de recompensas.",
    icon: Ticket,
  },
];

const SOCIAL_SUBTABS: {
  id: SocialSubTab;
  label: string;
  hint: string;
  icon: typeof Radio;
}[] = [
  {
    id: "lives",
    label: "Lives Twitch / Kick",
    hint: "Acompanhe canais parceiros e gerencie slots de lives.",
    icon: Radio,
  },
  {
    id: "chat",
    label: "Chat do Jogo",
    hint: "Leia e envie mensagens nos canais do PokéIdle sem abrir o navegador.",
    icon: MessageSquare,
  },
];

const PALETTE_META: {
  id: Exclude<DsTheme, "noctalia">;
  label: string;
  swatch: string;
  desc: string;
}[] = [
  {
    id: "unova",
    label: "Unova Cobalt (B2W2)",
    swatch: "#1d9bf0",
    desc: "Clássico Gen 5 azul & ciano",
  },
  {
    id: "cgear",
    label: "C-Gear Night",
    swatch: "#22d3ee",
    desc: "Escuro cyber para jogar à noite",
  },
  {
    id: "crimson",
    label: "Pokédex Crimson Hex",
    swatch: "#d93842",
    desc: "Vermelho clássico com hexágonos",
  },
  {
    id: "cobalt",
    label: "Slate & Cobalto (Claro)",
    swatch: "#2563eb",
    desc: "Claro limpo para ambientes iluminados",
  },
];

const DEFAULT_SETTINGS: GlobalSettings = {
  wsUrl: "wss://pokeidle.io",
  discordWebhookUrl: "",
  dailyReportHour: 0,
  reportTz: "America/Sao_Paulo",
  externalLoginWaitMin: 5,
  downAlertDelaySec: 120,
  minimizeToTrayOnClose: true,
  startMinimized: false,
  cardStyle: "padrao",
  language: "pt",
  sniperEnabled: false,
  autoSellEnabled: false,
  autoSellDryRun: false,
  marketSellAlert: false,
  marketSellAlertPct: 30,
  deckLayout: "grid",
  deckZoom: 1.0,
  deckUltra: false,
  deckReduceMotion: true,
  deckHuntExt: false,
  localApiEnabled: false,
  localApiAddr: "127.0.0.1:47890",
  localApiToken: "",
  desktopNotifyEnabled: false,
  eventHookCommand: "",
  ntfyTopic: "",
  ntfyServer: "https://ntfy.sh",
  keepAwake: false,
  radarEnabled: true,
  sniperAntiBaitPct: 10,
  sniperDailyBudgetOrbs: 0,
  shinySniperMode: "off",
  shinySniperMaxPrice: 1500,
  shinySniperDailyOrbs: 2000,
  shinySniperDailyQty: 3,
  shinySniperReserve: 500,
  shinySniperMinMargin: 0.45,
  shinySniperMinProfit: 30,
  shinySniperMinSales: 3,
  shinySniperDiscount: 1.1,
  shinySniperPriceWeight: 0.35,
};

const EMPTY_EXTERNAL_THEME: ExternalTheme = {
  available: false,
  name: "Noctalia",
  appearance: "dark",
  path: "",
  vars: {},
  updatedAt: 0,
};

let appliedExternalVarKeys: string[] = [];

function clearExternalThemeVars(el: HTMLElement) {
  for (const key of appliedExternalVarKeys) {
    el.style.removeProperty(key);
  }
  appliedExternalVarKeys = [];
}

function applyDocumentTheme(theme: DsTheme, externalTheme: ExternalTheme) {
  const root = document.documentElement;
  clearExternalThemeVars(root);

  if (theme === "noctalia" && externalTheme.available) {
    root.setAttribute("data-theme", "noctalia");
    root.setAttribute("data-appearance", externalTheme.appearance || "dark");
    const nextKeys: string[] = [];
    for (const [k, v] of Object.entries(externalTheme.vars || {})) {
      if (k.startsWith("--") && typeof v === "string" && v.trim() !== "") {
        root.style.setProperty(k, v);
        nextKeys.push(k);
      }
    }
    appliedExternalVarKeys = nextKeys;
    return;
  }

  root.removeAttribute("data-appearance");
  const resolved = theme === "noctalia" ? "unova" : theme;
  root.setAttribute("data-theme", resolved);
}

function readInitialTheme(): DsTheme {
  try {
    const saved = localStorage.getItem("pokemngr.dsTheme.v2");
    if (
      saved === "unova" ||
      saved === "cgear" ||
      saved === "crimson" ||
      saved === "cobalt" ||
      saved === "noctalia"
    ) {
      return saved;
    }
    return "unova";
  } catch {
    return "unova";
  }
}

function saveTheme(theme: DsTheme) {
  try {
    localStorage.setItem("pokemngr.dsTheme.v2", theme);
  } catch {
    // Ignore storage unavailability
  }
}

function currentThemeLabel(theme: DsTheme, externalTheme: ExternalTheme): string {
  if (theme === "noctalia" && externalTheme.available) {
    return externalTheme.name || "Noctalia";
  }
  if (theme === "cgear") return "C-Gear Night";
  if (theme === "crimson") return "Crimson Hex";
  if (theme === "cobalt") return "Claro";
  return "Unova B2W2";
}

function formatClaimPassesToast(count: number): string {
  return count > 0
    ? `${count} passe(s) diário(s) resgatados!`
    : "Nenhum passe pendente para resgate.";
}

function currentThemeSwatch(theme: DsTheme): string {
  if (theme === "cgear") return "#22d3ee";
  if (theme === "crimson") return "#d93842";
  if (theme === "cobalt") return "#2563eb";
  if (theme === "noctalia") return "var(--bento-accent)";
  return "#1d9bf0";
}

class TabErrorBoundary extends React.Component<
  { tabKey: string; children: React.ReactNode },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidCatch(error: Error, info: React.ErrorInfo) {
    api
      .logFrontendError(
        `react:${this.props.tabKey}`,
        error.message || String(error),
        info.componentStack || error.stack || ""
      )
      .catch(() => {});
  }
  componentDidUpdate(prevProps: { tabKey: string }) {
    if (prevProps.tabKey !== this.props.tabKey && this.state.error) {
      this.setState({ error: null });
    }
  }
  render() {
    if (this.state.error) {
      return (
        <div className="unova-panel p-6 max-w-xl mx-auto mt-8 space-y-3 text-xs">
          <div className="font-bold text-sm text-[var(--danger-ink)]">
            Erro ao renderizar esta área
          </div>
          <pre className="whitespace-pre-wrap font-mono text-[11px] px-inset p-3 overflow-auto text-[var(--ink)]">
            {this.state.error.message}
          </pre>
          <button
            type="button"
            onClick={() => this.setState({ error: null })}
            className="ds-btn ds-btn-blue"
          >
            Tentar novamente
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}

export function App() {
  const [workspace, setWorkspace] = useState<WorkspaceId>("dashboard");
  const [dashSub, setDashSub] = useState<DashboardSubTab>("overview");
  const [socialSub, setSocialSub] = useState<SocialSubTab>("lives");
  const [theme, setTheme] = useState<DsTheme>(readInitialTheme);
  const [externalTheme, setExternalTheme] = useState<ExternalTheme>(EMPTY_EXTERNAL_THEME);
  const [snap, setSnap] = useState<TelemetrySnapshot>(() => ({
    serverTimeMs: Date.now(),
    bridgePort: 0,
    accounts: [],
  }));
  const [settings, setSettings] = useState<GlobalSettings>(DEFAULT_SETTINGS);
  const [toast, setToast] = useState<string | null>(null);
  const [claimingPasses, setClaimingPasses] = useState(false);

  useEffect(() => {
    applyDocumentTheme(theme, externalTheme);
    saveTheme(theme);
  }, [theme, externalTheme]);

  const showToast = (msg: string) => {
    setToast(msg);
    setTimeout(() => {
      setToast((cur) => (cur === msg ? null : cur));
    }, 3500);
  };

  useEffect(() => {
    api.getSnapshot().then(setSnap).catch(() => {});
    api.getSettings().then(setSettings).catch(() => {});
    api.getExternalTheme().then(setExternalTheme).catch(() => {});
    const offTelemetry = api.onTelemetry((next) => setSnap(next));
    const offTheme = api.onExternalTheme((next) => setExternalTheme(next));
    return () => {
      if (typeof offTelemetry === "function") offTelemetry();
      if (typeof offTheme === "function") offTheme();
    };
  }, []);

  const openBridges = snap.accounts.filter((a) => a.bridgeAttached).length;
  const claimablePasses = snap.accounts.filter(
    (a) => a.state === "ONLINE" && a.pass.canClaim
  ).length;

  const isDeckFullView = workspace === "dashboard" && dashSub === "deck";
  const boundaryKey = `${workspace}:${dashSub}:${socialSub}`;

  const handleReorderAccounts = async (ids: number[]) => {
    try {
      await api.reorderAccounts(ids);
    } catch {
      // Ignore
    }
  };

  const handleClaimAllPasses = async () => {
    setClaimingPasses(true);
    try {
      const count = await api.claimAllPasses();
      showToast(formatClaimPassesToast(count));
    } catch (e) {
      showToast(`Erro ao resgatar passes: ${String(e)}`);
    }
    setClaimingPasses(false);
  };

  const handleToggleAllGames = async () => {
    const onDeckTab = workspace === "dashboard" && dashSub === "deck";
    const closing = openBridges > 0 || onDeckTab;
    try {
      if (closing) {
        await api.closeAllGameWindows();
        if (onDeckTab) {
          setDashSub("overview");
        }
        showToast("Telas do Deck fechadas.");
      } else {
        await api.openAllGameWindows();
        showToast("Janelas do Deck abertas.");
      }
    } catch (e) {
      showToast(`Erro ao alternar janelas do Deck: ${String(e)}`);
    }
  };

  return (
    <div className="unova-canvas flex flex-col h-screen w-screen overflow-hidden text-[var(--ink)]">
      {/* UNOVA HEX TOP BAR — 5 CHAMFERED WORKSPACES */}
      <header className="unova-topbar shrink-0 px-4 sm:px-5 py-2.5 flex items-center justify-between gap-3 flex-wrap">
        {/* Brand Hex Mark + Live Bridge Status */}
        <div className="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={() => {
              setWorkspace("dashboard");
              setDashSub("overview");
            }}
            className="flex items-center gap-2.5 cursor-pointer"
          >
            <div className="unova-brand-hex">
              <span>P</span>
            </div>
            <span className="font-extrabold text-[15px] tracking-wide ds-text text-[var(--ink)]">
              POKEMNGR
            </span>
          </button>

          <div
            title={
              snap.memory && snap.memory.totalBytes > 0
                ? `Bridge local porta ${snap.bridgePort || "OFF"} · App: ${fmtBytes(snap.memory.appBytes)} · WebView: ${fmtBytes(snap.memory.webViewBytes)} (${snap.memory.processCount} proc.)`
                : "Status do Bridge WS local para conectar janelas do jogo sem derrubar o bot"
            }
            className="hidden md:inline-flex items-center gap-1.5 rounded-full bg-black/25 border border-[var(--border-mid)] px-2.5 py-1 text-[10.5px] font-mono-num text-[var(--ink-muted)]"
          >
            <span
              className={`w-2 h-2 rounded-full ${
                snap.bridgePort ? "bg-[var(--ok)] animate-ds-led" : "bg-[var(--ink-subtle)]"
              }`}
            />
            <span>{snap.bridgePort ? `Bridge :${snap.bridgePort}` : "Bridge OFF"}</span>
            {snap.memory && snap.memory.totalBytes > 0 ? (
              <span className="text-[var(--ink-subtle)]">
                · {fmtBytes(snap.memory.totalBytes)}
              </span>
            ) : null}
          </div>
        </div>

        {/* Centered 5-Area Chamfered B2W2 Navigation */}
        <nav
          aria-label="Navegação principal"
          className="inline-flex items-center gap-1 overflow-x-auto max-w-full py-0.5"
        >
          {WORKSPACES.map((item) => {
            const Icon = item.icon;
            const active = workspace === item.id;
            return (
              <button
                key={item.id}
                type="button"
                title={item.hint}
                onClick={() => setWorkspace(item.id)}
                className={`hex-nav-chip ${active ? "is-active" : ""}`}
              >
                <span className="ds-text">
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  {item.label}
                </span>
              </button>
            );
          })}
        </nav>

        {/* Right Controls: Claim Passes + Palette Picker + Deck CTA */}
        <div className="flex items-center gap-2 shrink-0">
          {claimablePasses > 0 ? (
            <button
              type="button"
              disabled={claimingPasses}
              onClick={handleClaimAllPasses}
              title="Resgata automaticamente as recompensas prontas do Passe Diário em todas as contas online"
              className="ds-btn ds-btn-green ds-btn-sm"
            >
              <Gift className="w-3.5 h-3.5" />
              Passe ({claimablePasses})
            </button>
          ) : null}

          {/* Palette Picker Popover */}
          <Popover className="relative">
            <PopoverButton
              title="Trocar paleta da interface (Unova Cobalt, C-Gear Night, Pokédex Crimson, Claro)"
              className="ds-btn ds-btn-slate ds-btn-sm"
            >
              <span
                className="w-2.5 h-2.5 rounded-full shrink-0 border border-white/40"
                style={{ backgroundColor: currentThemeSwatch(theme) }}
              />
              <span className="hidden sm:inline">{currentThemeLabel(theme, externalTheme)}</span>
              <Palette className="w-3.5 h-3.5 sm:hidden" />
            </PopoverButton>
            <PopoverPanel
              anchor="bottom end"
              className="z-50 mt-1.5 w-60 rounded-xl border border-[var(--border-dark)] bg-[var(--panel-bg)] p-1.5 shadow-2xl"
            >
              {({ close }) => (
                <div className="space-y-0.5">
                  <div className="px-2.5 py-1 text-[10px] font-bold text-[var(--ink-subtle)]">
                    Estilo &amp; Paleta Unova Hex
                  </div>
                  {PALETTE_META.map((pal) => {
                    const selected = theme === pal.id;
                    return (
                      <button
                        key={pal.id}
                        type="button"
                        onClick={() => {
                          setTheme(pal.id);
                          close();
                        }}
                        className={`w-full flex items-center gap-2.5 px-2.5 py-2 rounded-lg text-left transition-colors cursor-pointer ${
                          selected
                            ? "bg-[var(--bento-accent-soft)] text-[var(--ink)] border border-[var(--bento-accent)]/40"
                            : "hover:bg-[var(--panel-deep)] text-[var(--ink)] border border-transparent"
                        }`}
                      >
                        <span
                          className="w-3 h-3 rounded-full shrink-0 border border-white/40"
                          style={{ backgroundColor: pal.swatch }}
                        />
                        <div className="min-w-0">
                          <div className="text-xs font-bold leading-tight">{pal.label}</div>
                          <div className="text-[10px] text-[var(--ink-subtle)]">{pal.desc}</div>
                        </div>
                      </button>
                    );
                  })}

                  {externalTheme.available ? (
                    <button
                      type="button"
                      onClick={() => {
                        setTheme("noctalia");
                        close();
                      }}
                      className={`w-full flex items-center gap-2.5 px-2.5 py-2 rounded-lg text-left transition-colors cursor-pointer ${
                        theme === "noctalia"
                          ? "bg-[var(--bento-accent-soft)] text-[var(--ink)] border border-[var(--bento-accent)]/40"
                          : "hover:bg-[var(--panel-deep)] text-[var(--ink)] border border-transparent"
                      }`}
                    >
                      <Palette className="w-3.5 h-3.5 text-[var(--bento-accent-ink)] shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-bold leading-tight">
                          {externalTheme.name || "Noctalia"}
                        </div>
                        <div className="text-[10px] text-[var(--ink-subtle)]">
                          Tema sincronizado do sistema
                        </div>
                      </div>
                    </button>
                  ) : null}
                </div>
              )}
            </PopoverPanel>
          </Popover>

          <button
            type="button"
            disabled={snap.accounts.length === 0 && openBridges === 0}
            onClick={handleToggleAllGames}
            title={
              openBridges > 0
                ? "Fecha todas as janelas visuais do jogo (o bot continua rodando leve em segundo plano)"
                : "Abre as janelas oficiais do jogo no Deck Visual sem desconectar o bot"
            }
            className={`hex-nav-chip ${openBridges > 0 ? "is-active" : ""}`}
          >
            <span className="ds-text">
              {openBridges > 0 ? (
                <>
                  <EyeOff className="w-3.5 h-3.5" />
                  Fechar ({openBridges})
                </>
              ) : (
                <>
                  <Eye className="w-3.5 h-3.5" />
                  Abrir Deck
                </>
              )}
            </span>
          </button>
        </div>
      </header>

      {/* SECONDARY SUB-BAR FOR DASHBOARD & SOCIAL */}
      {workspace === "dashboard" ? (
        <div className="unova-subbar shrink-0 px-4 sm:px-5 py-1.5 flex items-center justify-between gap-2 flex-wrap">
          <div className="flex items-center gap-1 overflow-x-auto max-w-full">
            {DASHBOARD_SUBTABS.map((sub) => {
              const Icon = sub.icon;
              const active = dashSub === sub.id;
              return (
                <button
                  key={sub.id}
                  type="button"
                  title={sub.hint}
                  onClick={() => setDashSub(sub.id)}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-[11.5px] font-bold transition-colors cursor-pointer whitespace-nowrap ${
                    active
                      ? "bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)] border border-[var(--bento-accent)]/40"
                      : "text-[var(--ink-muted)] hover:text-[var(--ink)] hover:bg-black/15 border border-transparent"
                  }`}
                >
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  <span>{sub.label}</span>
                  {sub.id === "passe" && claimablePasses > 0 ? (
                    <span className="w-2 h-2 rounded-full bg-[var(--ok)]" />
                  ) : null}
                  {sub.id === "deck" && openBridges > 0 ? (
                    <span className="font-mono-num text-[10px] px-1.5 rounded-full bg-[var(--bento-accent)] text-[var(--bento-on-accent)] font-extrabold">
                      {openBridges}
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>
          <span className="hidden lg:inline text-[11px] text-[var(--ink-muted)]">
            {DASHBOARD_SUBTABS.find((s) => s.id === dashSub)?.hint}
          </span>
        </div>
      ) : null}

      {workspace === "social" ? (
        <div className="unova-subbar shrink-0 px-4 sm:px-5 py-1.5 flex items-center justify-between gap-2 flex-wrap">
          <div className="flex items-center gap-1">
            {SOCIAL_SUBTABS.map((sub) => {
              const Icon = sub.icon;
              const active = socialSub === sub.id;
              return (
                <button
                  key={sub.id}
                  type="button"
                  title={sub.hint}
                  onClick={() => setSocialSub(sub.id)}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-[11.5px] font-bold transition-colors cursor-pointer ${
                    active
                      ? "bg-[var(--bento-accent-soft)] text-[var(--bento-accent-ink)] border border-[var(--bento-accent)]/40"
                      : "text-[var(--ink-muted)] hover:text-[var(--ink)] hover:bg-black/15 border border-transparent"
                  }`}
                >
                  <Icon className="w-3.5 h-3.5 shrink-0" />
                  <span>{sub.label}</span>
                </button>
              );
            })}
          </div>
          <span className="hidden md:inline text-[11px] text-[var(--ink-muted)]">
            {SOCIAL_SUBTABS.find((s) => s.id === socialSub)?.hint}
          </span>
        </div>
      ) : null}

      {/* Update Available Banner */}
      <UpdateBanner />

      {/* MAIN WORKSPACE CANVAS */}
      <main
        className={
          isDeckFullView
            ? "flex-1 overflow-hidden p-0 ds-themed-view"
            : "flex-1 overflow-y-auto px-4 sm:px-6 py-4"
        }
      >
        <TabErrorBoundary tabKey={boundaryKey}>
          <div
            key={boundaryKey}
            className={
              isDeckFullView
                ? "h-full animate-ds-tab"
                : "max-w-[1440px] mx-auto space-y-4 animate-ds-tab"
            }
          >
            {workspace === "dashboard" && dashSub === "overview" ? (
              <BentoDashboard
                accounts={snap.accounts}
                bridgePort={snap.bridgePort}
                serverTimeMs={snap.serverTimeMs}
                settings={settings}
                onToast={showToast}
                onNavigate={(ws) => setWorkspace(ws)}
                onOpenDeck={() => setDashSub("deck")}
                onReorderAccounts={handleReorderAccounts}
              />
            ) : null}

            {workspace === "dashboard" && dashSub === "deck" ? (
              <DeckView
                accounts={snap.accounts}
                settings={settings}
                onSettingsChange={setSettings}
                onToast={showToast}
              />
            ) : null}

            {workspace === "dashboard" && dashSub === "mapa" ? (
              <MapaView
                accounts={snap.accounts}
                bridgePort={snap.bridgePort}
                onToast={showToast}
              />
            ) : null}

            {workspace === "dashboard" && dashSub === "inventario" ? (
              <div className="ds-themed-view">
                <InventoryView
                  accounts={snap.accounts}
                  bridgePort={snap.bridgePort}
                  onToast={showToast}
                />
              </div>
            ) : null}

            {workspace === "dashboard" && dashSub === "passe" ? (
              <div className="ds-themed-view">
                <PassView
                  accounts={snap.accounts}
                  serverTimeMs={snap.serverTimeMs}
                  onToast={showToast}
                />
              </div>
            ) : null}

            {workspace === "mercado" ? (
              <div className="ds-themed-view">
                <MarketView
                  accounts={snap.accounts}
                  bridgePort={snap.bridgePort}
                  settings={settings}
                  onSettingsChange={setSettings}
                  onToast={showToast}
                />
              </div>
            ) : null}

            {workspace === "pvp" ? (
              <div className="ds-themed-view">
                <PvpView bridgePort={snap.bridgePort} onToast={showToast} />
              </div>
            ) : null}

            {workspace === "social" && socialSub === "lives" ? (
              <div className="ds-themed-view">
                <LivesView onToast={showToast} />
              </div>
            ) : null}

            {workspace === "social" && socialSub === "chat" ? (
              <div className="ds-themed-view">
                <ChatView
                  accounts={snap.accounts}
                  bridgePort={snap.bridgePort}
                  onToast={showToast}
                />
              </div>
            ) : null}

            {workspace === "sistema" ? (
              <div className="ds-themed-view">
                <SettingsView
                  settings={settings}
                  serverTimeMs={snap.serverTimeMs}
                  onSettingsChange={setSettings}
                  onToast={showToast}
                />
              </div>
            ) : null}
          </div>
        </TabErrorBoundary>
      </main>

      {/* Modern Floating Toast */}
      <DsToast message={toast} />
    </div>
  );
}

export default App;
