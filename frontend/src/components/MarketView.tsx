import { useEffect, useState } from "react";
import {
  RefreshCw,
  Star,
  Crosshair,
  Bell,
  Trash2,
  Plus,
  ShoppingCart,
  Wallet,
  TrendingUp,
  TrendingDown,
  Calculator,
  Search,
  BarChart3,
  X,
  Sparkles,
  ChevronLeft,
  ChevronRight,
  Eye,
  Loader2,
  Pencil,
} from "lucide-react";
import {
  AccountTelemetry,
  GlobalSettings,
  ListingDetail,
  MarketLogEntry,
  MarketRule,
  MarketSellRule,
  PokemonDetail,
  fmtCompact,
} from "../lib/types";
import { TYPES } from "../lib/gameData";
import { api } from "../lib/api";
import { ItemSprite, PokemonSprite } from "./PokemonSprite";
import { DsConfirmDialog, DsDialog, DsTypeBadge } from "./DsPrimitives";
import { MarketAutoSellTab } from "./MarketAutoSellTab";
import { ShinySniperTab } from "./ShinySniperTab";
import { GRADE_PILL_BG, PokemonSheetModal } from "./PokemonSheetModal";
import {
  InflationChart,
  InflationPoint,
  PriceSeriesChart,
  PriceSeriesPoint,
  Sparkline,
} from "./MarketCharts";

type MarketSubTab =
  | "prices"
  | "vitrine"
  | "tape"
  | "stats"
  | "rules"
  | "shinysniper"
  | "autosell"
  | "mine";

function formatEditableAt(raw: unknown): string {
  const ms = Number(raw || 0);
  if (!Number.isFinite(ms) || ms <= 0) return "";
  return new Date(ms).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
}

interface ItemMetaEntry {
  id: number;
  name: string;
  icon: string;
  category?: string;
  rare?: boolean;
}

interface MoverEntry {
  name: string;
  price: number;
  changePct: number;
  sales: number;
  spark: number[];
}

function isSniperEnabled(ov: Record<string, unknown> | null): boolean {
  return Boolean(ov?.sniperEnabled);
}

function extractRows(res: Record<string, unknown>): Record<string, unknown>[] {
  return (res.linhas as Record<string, unknown>[]) || [];
}

function extractVitrinePageResult(res: Record<string, unknown>) {
  const rows = extractRows(res);
  return {
    rows,
    total: Number(res.total || rows.length),
    perPage: Number(res.porPagina || 24),
  };
}

interface VitrineCardData {
  id: number;
  name: string;
  level: number;
  looktype: number;
  shiny: boolean;
  types: string[];
  potency: number;
  quality: number;
  ivSoma: number;
  nota: number;
  faixa: string;
  tmElemental: string;
  tmAoe: boolean;
  seller: string;
  price: number;
  moeda: string;
  detail: PokemonDetail | null;
  raw: Record<string, unknown>;
}

function extractVitrineCard(ad: Record<string, unknown>, fallbackMoeda: string): VitrineCardData {
  const detail = (ad.pokemonDetail as PokemonDetail | undefined) || null;
  const ficha =
    (ad.ficha as Record<string, unknown> | undefined) ||
    (ad.pokemon as Record<string, unknown> | undefined) ||
    ad;
  const shiny = detail ? detail.shiny : Boolean(ficha.shiny || ad.shiny);
  const look =
    (detail ? detail.looktype : 0) ||
    Number((shiny && ficha.lookShiny ? ficha.lookShiny : ficha.looktype) || ad.looktype || 0);
  const name =
    (detail ? detail.apelido || detail.nome : "") ||
    String(ficha.nome || ficha.especie || ad.nome || "Pokémon");
  const level =
    (detail ? detail.level : 0) || Number(ficha.level || ficha.nivel || ad.level || 0);
  const types =
    detail && Array.isArray(detail.tipos) && detail.tipos.length > 0
      ? detail.tipos
      : Array.isArray(ad.tipos)
      ? (ad.tipos as string[])
      : [];
  const potency = (detail ? detail.potencia : 0) || Number(ficha.potencia || 0);
  const quality =
    (detail ? detail.qualidade : 0) || Number(ficha.quality || ficha.qualidade || 0);
  const ivSoma = (detail ? detail.ivSoma : 0) || Number(ficha.ivTotal || 0);
  const nota = detail ? detail.nota : 0;
  const faixa = detail ? detail.faixa : "";
  const tmElemental = String(ad.tmElemental || ficha.tmElemental || "");
  const tmAoe = Boolean(ad.tmAoe || ficha.tmAoe);
  const seller = String(ad.vendedor || "?");
  const price = Number(ad.preco || 0);
  const moedaVal = String(ad.moeda || fallbackMoeda);
  return {
    id: Number(ad.id || 0),
    name,
    level,
    looktype: look,
    shiny,
    types,
    potency,
    quality,
    ivSoma,
    nota,
    faixa,
    tmElemental,
    tmAoe,
    seller,
    price,
    moeda: moedaVal,
    detail,
    raw: ad,
  };
}

function buildListingFromVitrine(card: VitrineCardData): ListingDetail {
  return {
    id: card.id,
    kind: "pokemon",
    nome: card.name,
    qtd: 1,
    preco: card.price,
    moeda: card.moeda === "orb" ? "orb" : "gold",
    vendedor: card.seller,
    estado: "aberto",
    pokemon: card.detail || undefined,
  };
}

function parseInflation(stats: Record<string, unknown> | null, moeda: "gold" | "orb"): InflationPoint[] {
  if (!stats) return [];
  const inf = stats.inflacao as Record<string, unknown> | undefined;
  const rawList = (moeda === "orb" ? inf?.itensGema : inf?.itensOuro) as
    | Record<string, unknown>[]
    | undefined;
  if (!Array.isArray(rawList)) return [];
  const out: InflationPoint[] = [];
  for (const p of rawList) {
    const day = String(p?.dia || "");
    const idx = Number(p?.indice);
    if (day && Number.isFinite(idx)) {
      out.push({ day, index: idx });
    }
  }
  return out;
}

function parseMovers(
  stats: Record<string, unknown> | null,
  moeda: "gold" | "orb",
  dir: "up" | "down"
): MoverEntry[] {
  if (!stats) return [];
  const wantMoeda = moeda === "orb" ? "gema" : "ouro";
  const tend = stats.tendencias as Record<string, unknown> | undefined;
  const raw = (
    dir === "up"
      ? tend?.sobem || stats.maioresAltas
      : tend?.caem || stats.maioresQuedas
  ) as Record<string, unknown>[] | undefined;
  if (!Array.isArray(raw)) return [];
  const out: MoverEntry[] = [];
  for (const g of raw) {
    const gMoeda = String(g?.moeda || "");
    if (gMoeda && gMoeda !== wantMoeda && gMoeda !== moeda) continue;
    const name = String(g?.nome || "").trim();
    if (!name) continue;
    const varRaw = Number(g?.variacao);
    const pct = Number.isFinite(varRaw)
      ? Math.abs(varRaw) <= 10
        ? varRaw * 100
        : varRaw
      : 0;
    const serieRaw = Array.isArray(g?.serie) ? g.serie : [];
    const spark = serieRaw.map((x) => Number(x)).filter((n) => Number.isFinite(n));
    out.push({
      name,
      price: Number(g?.depois || g?.mediana || g?.media || 0),
      changePct: pct,
      sales: Number(g?.vendas || 0),
      spark: spark.slice(-14),
    });
  }
  return out.slice(0, 6);
}

function parseSeriesPoints(res: Record<string, unknown> | null): PriceSeriesPoint[] {
  if (!res) return [];
  const pts = (res.pontos as Record<string, unknown>[]) || [];
  if (!Array.isArray(pts)) return [];
  const out: PriceSeriesPoint[] = [];
  for (const p of pts) {
    const day = String(p?.dia || "");
    const median = Number(p?.mediana);
    if (!day || !Number.isFinite(median)) continue;
    out.push({
      day,
      median,
      p25: Number(p?.p25) || median,
      p75: Number(p?.p75) || median,
      sales: Number(p?.vendas || 0),
      units: Number(p?.unidades || 0),
    });
  }
  return out;
}

function formatRuleTitle(r: MarketRule): string {
  if (r.spec.target === "pokemon") {
    const parts: string[] = [r.spec.query?.trim() || "Qualquer Pokémon"];
    if (r.spec.onlyShiny) parts.push("Shiny");
    if (r.spec.onlyP5) parts.push("P5");
    if (r.spec.onlyZMove) parts.push("Z-Move");
    if (r.spec.onlyTmAoe) parts.push("AoE");
    if (r.spec.minIv && r.spec.minIv > 0) parts.push(`IV≥${r.spec.minIv}`);
    if (r.spec.minLevel && r.spec.minLevel > 0) parts.push(`Lv≥${r.spec.minLevel}`);
    return parts.join(" · ");
  }
  return r.spec.itemName || `Item #${r.spec.itemId}`;
}

export function MarketView({
  accounts,
  bridgePort,
  settings,
  onSettingsChange,
  onToast,
}: {
  accounts: AccountTelemetry[];
  bridgePort: number;
  settings: GlobalSettings;
  onSettingsChange: (gs: GlobalSettings) => void;
  onToast: (msg: string) => void;
}) {
  const [sub, setSub] = useState<MarketSubTab>("prices");
  const [overview, setOverview] = useState<Record<string, unknown> | null>(null);
  const [loading, setLoading] = useState(false);
  const [search, setSearch] = useState("");
  const [moeda, setMoeda] = useState<"gold" | "orb">("gold");
  const [buyerId, setBuyerId] = useState<number>(0);

  // Item listings modal
  const [openItem, setOpenItem] = useState<{ id: number; listings: Record<string, unknown>[] } | null>(null);

  // Vitrine
  const [vitrineQuery, setVitrineQuery] = useState("");
  const [vitrineOrder, setVitrineOrder] = useState<"baratos" | "recentes" | "caros">("baratos");
  const [vitrineElement, setVitrineElement] = useState("");
  const [vitrineShiny, setVitrineShiny] = useState(false);
  const [vitrineP5, setVitrineP5] = useState(false);
  const [vitrineZMove, setVitrineZMove] = useState(false);
  const [vitrineAoe, setVitrineAoe] = useState(false);
  const [vitrinePage, setVitrinePage] = useState(0);
  const [vitrineTotal, setVitrineTotal] = useState(0);
  const [vitrinePerPage, setVitrinePerPage] = useState(24);
  const [vitrineLoading, setVitrineLoading] = useState(false);
  const [vitrineRows, setVitrineRows] = useState<Record<string, unknown>[]>([]);
  const [inspectedVitrine, setInspectedVitrine] = useState<VitrineCardData | null>(null);

  // Tape
  const [tapeMode, setTapeMode] = useState<"global" | "sales" | "buys">("global");
  const [tapeRows, setTapeRows] = useState<Record<string, unknown>[]>([]);

  // Guide Stats & Series Chart
  const [guideDays, setGuideDays] = useState(7);
  const [guideStats, setGuideStats] = useState<Record<string, unknown> | null>(null);
  const [seriesTarget, setSeriesTarget] = useState<string | null>(null);
  const [seriesPoints, setSeriesPoints] = useState<PriceSeriesPoint[]>([]);
  const [seriesLoading, setSeriesLoading] = useState(false);

  // Rules & Sniper
  const [sniperEnabled, setSniperEnabled] = useState(false);
  const [rules, setRules] = useState<MarketRule[]>([]);
  const [sellRules, setSellRules] = useState<MarketSellRule[]>([]);
  const [logs, setLogs] = useState<MarketLogEntry[]>([]);
  const [newRuleKind, setNewRuleKind] = useState<"alert" | "snipe">("alert");
  const [newTarget, setNewTarget] = useState<"item" | "pokemon">("item");
  const [newItemId, setNewItemId] = useState(70000);
  const [newItemName, setNewItemName] = useState("Bronze Boss Token");
  const [newMaxPrice, setNewMaxPrice] = useState(100000);
  const [newPctBelow, setNewPctBelow] = useState(0);
  const [newBudget, setNewBudget] = useState(500000);
  const [newPokeQuery, setNewPokeQuery] = useState("");
  const [newOnlyShiny, setNewOnlyShiny] = useState(true);
  const [newOnlyP5, setNewOnlyP5] = useState(false);
  const [newOnlyZMove, setNewOnlyZMove] = useState(false);
  const [newOnlyTmAoe, setNewOnlyTmAoe] = useState(false);
  const [newMinIv, setNewMinIv] = useState(0);
  const [newMinLevel, setNewMinLevel] = useState(0);
  const [sellPctDraft, setSellPctDraft] = useState(settings.marketSellAlertPct || 30);

  // Mine & Wallet + Fee Calc
  const [myListings, setMyListings] = useState<Record<string, unknown>[]>([]);
  const [wallet, setWallet] = useState<Record<string, unknown> | null>(null);
  const [calcPrice, setCalcPrice] = useState(1000000);
  const [calcFeePct, setCalcFeePct] = useState(15);
  const [editingListing, setEditingListing] = useState<{
    id: number;
    label: string;
    price: number;
    moeda: "gold" | "orb";
    shinyPokemon: boolean;
  } | null>(null);
  const [cancelingListing, setCancelingListing] = useState<{ id: number; label: string } | null>(null);
  const [listingActionBusy, setListingActionBusy] = useState(false);

  const onlineAccounts = accounts.filter((a) => a.state === "ONLINE");
  const activeBuyer = onlineAccounts.find((a) => a.id === buyerId) || onlineAccounts[0];

  useEffect(() => {
    setSellPctDraft(settings.marketSellAlertPct || 30);
  }, [settings.marketSellAlertPct]);

  const loadSeries = async (name: string) => {
    setSeriesTarget(name);
    setSeriesLoading(true);
    try {
      const res = await api.getMarketGuideSeries(name, moeda, guideDays);
      setSeriesPoints(parseSeriesPoints(res));
    } catch (e) {
      setSeriesPoints([]);
      onToast(`Série histórica: ${String(e)}`);
    }
    setSeriesLoading(false);
  };

  const loadOverview = async () => {
    setLoading(true);
    try {
      const ov = await api.getMarketOverview();
      setOverview(ov);
      setSniperEnabled(isSniperEnabled(ov));
    } catch (e) {
      onToast(`Mercado: ${String(e)}`);
    }
    setLoading(false);
  };

  const loadRules = async () => {
    const [r, sr, l] = await Promise.all([
      api.listMarketRules().catch(() => []),
      api.listMarketSellRules().catch(() => []),
      api.listMarketLog().catch(() => []),
    ]);
    setRules(Array.isArray(r) ? r : []);
    setSellRules(Array.isArray(sr) ? sr : []);
    setLogs(Array.isArray(l) ? l : []);
  };

  const refreshMyListings = async (accId: number) => {
    try {
      const res = await api.getMarketMyListings(accId);
      setMyListings(extractRows(res));
    } catch {
      // ignore transient errors
    }
  };

  useEffect(() => {
    if (onlineAccounts.length > 0 && !overview) {
      loadOverview();
    }
    loadRules();
  }, [onlineAccounts.length]);

  const loadVitrine = async (pageOverride?: number) => {
    if (!activeBuyer) return;
    const targetPage = pageOverride !== undefined ? pageOverride : vitrinePage;
    const filters = {
      tipo: "pokemon",
      moeda,
      ordem: vitrineOrder,
      busca: vitrineQuery.trim(),
      elemento: vitrineElement,
      soShiny: vitrineShiny,
      soP5: vitrineP5,
      soTmElemental: vitrineZMove,
      soTmAoe: vitrineAoe,
      pagina: targetPage,
    };
    const buyerIdNow = activeBuyer.id;
    setVitrineLoading(true);
    try {
      const res = await api.getMarketVitrine(filters, buyerIdNow);
      const parsed = extractVitrinePageResult(res);
      setVitrineRows(parsed.rows);
      setVitrineTotal(parsed.total);
      setVitrinePerPage(parsed.perPage);
      setVitrinePage(targetPage);
    } catch (e) {
      onToast(`Vitrine: ${String(e)}`);
    }
    setVitrineLoading(false);
  };

  useEffect(() => {
    if (sub === "vitrine" && activeBuyer) {
      loadVitrine(0);
    } else if (sub === "tape" && activeBuyer) {
      api
        .getMarketTape(tapeMode, 0, activeBuyer.id)
        .then((res) => setTapeRows((res.linhas as Record<string, unknown>[]) || []))
        .catch(() => {});
    } else if (sub === "stats") {
      api
        .getMarketGuideStats(guideDays)
        .then(setGuideStats)
        .catch((e) => onToast(`Stats: ${String(e)}`));
    } else if (sub === "mine" && activeBuyer) {
      api
        .getMarketMyListings(activeBuyer.id)
        .then((res) => setMyListings((res.linhas as Record<string, unknown>[]) || []))
        .catch(() => {});
      api
        .getMarketWallet(activeBuyer.id)
        .then(setWallet)
        .catch(() => {});
    }
  }, [sub, moeda, tapeMode, guideDays, vitrineOrder, vitrineElement, vitrineShiny, vitrineP5, vitrineZMove, vitrineAoe, activeBuyer?.id]);

  const itemsMeta = (overview?.itemsMeta as Record<string, ItemMetaEntry>) || {};

  const resumo = (overview?.resumo as Record<string, Record<string, number>>) || {};
  const medias = (overview?.medias as Record<string, Record<string, { media?: number }>>) || {};
  const favs = new Set<number>((overview?.favs as number[]) || []);
  const q = search.trim().toLowerCase();

  const itemRows = Object.entries(resumo)
    .map(([idStr, r]) => {
      const id = Number(idStr);
      const min = moeda === "orb" ? r.minOrb || 0 : r.minGold || 0;
      const avg = medias[idStr]?.[moeda]?.media || 0;
      const pctDiff = avg > 0 && min > 0 ? ((min - avg) / avg) * 100 : 0;
      const meta = itemsMeta[idStr];
      const name = meta?.name || `Item #${id}`;
      const icon = meta?.icon || "";
      return {
        id,
        name,
        icon,
        rare: Boolean(meta?.rare),
        ads: r.anuncios || 0,
        units: r.unidades || 0,
        min,
        avg,
        pctDiff,
        fav: favs.has(id),
      };
    })
    .filter((row) => {
      if (row.min <= 0) return false;
      if (q && !row.name.toLowerCase().includes(q) && !String(row.id).includes(q)) return false;
      return true;
    })
    .sort((a, b) => Number(b.fav) - Number(a.fav) || b.units - a.units);

  const handleOpenItem = async (itemId: number) => {
    if (!activeBuyer) return;
    try {
      const res = await api.getMarketItemListings(itemId, moeda, activeBuyer.id);
      setOpenItem({ id: itemId, listings: extractRows(res) });
    } catch (e) {
      onToast(`Erro: ${String(e)}`);
    }
  };

  const [pendingBuy, setPendingBuy] = useState<{
    id: number;
    qty: number;
    price: number;
  } | null>(null);
  const [buyingMarket, setBuyingMarket] = useState(false);

  const handleBuy = (ad: Record<string, unknown>) => {
    if (!activeBuyer) return;
    const id = Number(ad.id || 0);
    const qty = Number(ad.qtd || 1);
    const price = Number(ad.preco || 0);
    setPendingBuy({ id, qty, price });
  };

  const handleConfirmBuy = async () => {
    if (!activeBuyer || !pendingBuy) return;
    const buyerId = activeBuyer.id;
    const id = pendingBuy.id;
    const qty = pendingBuy.qty;
    const price = pendingBuy.price;
    setBuyingMarket(true);
    try {
      const res = await api.buyMarketListing(buyerId, id, qty, price, moeda);
      setPendingBuy(null);
      onToast(`Mercado: ${res.status} — ${res.detail}`);
      loadRules();
    } catch (e) {
      onToast(`Falha na compra: ${String(e)}`);
    }
    setBuyingMarket(false);
  };

  const handleAddRule = async () => {
    const spec =
      newTarget === "pokemon"
        ? {
            target: "pokemon" as const,
            query: newPokeQuery.trim(),
            moeda,
            maxPrice: newMaxPrice,
            onlyShiny: newOnlyShiny,
            onlyP5: newOnlyP5,
            onlyZMove: newOnlyZMove,
            onlyTmAoe: newOnlyTmAoe,
            minIv: newMinIv,
            minLevel: newMinLevel,
            dailyBudget: newRuleKind === "snipe" ? newBudget : 0,
            accountIds: activeBuyer ? [activeBuyer.id] : [],
          }
        : {
            target: "item" as const,
            itemId: newItemId,
            itemName: newItemName || `Item #${newItemId}`,
            moeda,
            maxPrice: newMaxPrice,
            maxPctBelow: newPctBelow,
            dailyBudget: newRuleKind === "snipe" ? newBudget : 0,
            accountIds: activeBuyer ? [activeBuyer.id] : [],
          };
    const rule: MarketRule = {
      id: 0,
      kind: newRuleKind,
      enabled: true,
      spec,
      spent: 0,
      spentDay: "",
      lastFire: 0,
      createdAt: 0,
    };
    try {
      await api.saveMarketRule(rule);
      onToast("Regra criada!");
      loadRules();
    } catch (e) {
      onToast(`Erro: ${String(e)}`);
    }
  };

  const handleToggleSellAlert = async (enabled: boolean, pct: number) => {
    const safePct = Math.max(5, Math.min(500, pct || 30));
    const nextSettings: GlobalSettings = {
      ...settings,
      marketSellAlert: enabled,
      marketSellAlertPct: safePct,
    };
    const msg = enabled
      ? `Alerta de venda acima da média ligado (+${safePct}%)`
      : "Alerta de venda acima da média desligado";
    try {
      await api.setMarketSellAlert(enabled, safePct);
      onSettingsChange(nextSettings);
      onToast(msg);
    } catch (e) {
      onToast(`Erro: ${String(e)}`);
    }
  };

  const handleToggleSniper = async () => {
    const next = !sniperEnabled;
    await api.setSniperEnabled(next);
    setSniperEnabled(next);
    onToast(next ? "Sniper LIGADO (com orçamento diário)" : "Sniper DESLIGADO");
  };

  const handleConfirmEditListing = async () => {
    if (!activeBuyer || !editingListing) return;
    const accId = activeBuyer.id;
    const listingId = editingListing.id;
    const nextPrice = Math.max(2, Math.floor(editingListing.price));
    const nextMoeda = editingListing.shinyPokemon ? "orb" : editingListing.moeda;
    setListingActionBusy(true);
    try {
      const res = await api.editMarketListing(accId, listingId, nextPrice, nextMoeda);
      setEditingListing(null);
      onToast(`Editar anúncio #${listingId}: ${res.status} — ${res.detail}`);
      refreshMyListings(accId);
      loadRules();
    } catch (e) {
      onToast(`Erro ao editar: ${String(e)}`);
    }
    setListingActionBusy(false);
  };

  const handleConfirmCancelListing = async () => {
    if (!activeBuyer || !cancelingListing) return;
    const accId = activeBuyer.id;
    const listingId = cancelingListing.id;
    setListingActionBusy(true);
    try {
      const res = await api.cancelMarketListing(accId, listingId);
      setCancelingListing(null);
      onToast(`Cancelar anúncio #${listingId}: ${res.status} — ${res.detail}`);
      refreshMyListings(accId);
      loadRules();
    } catch (e) {
      onToast(`Erro ao cancelar: ${String(e)}`);
    }
    setListingActionBusy(false);
  };

  return (
    <div className="space-y-4">
      {/* Header Controls */}
      <div className="px-box p-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-1.5 flex-wrap text-xs">
          {(
            [
              ["prices", "Preços"],
              ["vitrine", "Vitrine Pokémon"],
              ["tape", "Histórico"],
              ["stats", "Estatísticas"],
              ["rules", `Alertas & Sniper (${rules.length})`],
              ["shinysniper", "Sniper Shinies & Radar"],
              ["autosell", `Auto-Venda (${sellRules.length})`],
              ["mine", "Carteira & Anúncios"],
            ] as [MarketSubTab, string][]
          ).map(([id, label]) => (
            <button
              key={id}
              onClick={() => setSub(id)}
              className={`ds-btn ds-btn-sm ${
                sub === id ? "ds-btn-red" : "ds-btn-slate"
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2 text-xs">
          <select
            value={moeda}
            onChange={(e) => setMoeda(e.target.value as "gold" | "orb")}
            className="ds-input px-2.5 py-1.5 text-xs font-semibold"
          >
            <option value="gold">Ouro (Gold)</option>
            <option value="orb">Gemas (Orbs)</option>
          </select>
          <select
            value={activeBuyer?.id || 0}
            onChange={(e) => setBuyerId(Number(e.target.value))}
            className="ds-input px-2.5 py-1.5 text-xs font-semibold"
          >
            {onlineAccounts.length === 0 ? (
              <option value={0}>Sem conta online</option>
            ) : (
              onlineAccounts.map((a) => (
                <option key={a.id} value={a.id}>
                  Conta: {a.nick}
                </option>
              ))
            )}
          </select>
          <button
            disabled={loading}
            onClick={loadOverview}
            className="ds-btn ds-btn-slate ds-btn-sm !px-2.5"
            title="Atualizar mercado"
          >
            <RefreshCw className={`w-4 h-4 ${loading ? "animate-spin" : ""}`} />
          </button>
        </div>
      </div>

      {/* Prices Tab */}
      {sub === "prices" && (
        <div className="space-y-3">
          <div className="relative max-w-sm">
            <Search className="w-3.5 h-3.5 text-[var(--ink-muted)] absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filtrar item ou ID..."
              className="ds-input w-full pl-8 pr-3 py-2 text-xs font-medium"
            />
          </div>

          <div className="px-box overflow-hidden">
            <table className="w-full text-sm text-left">
              <thead className="bg-[var(--panel-alt)] text-[var(--ink-muted)] border-b border-[var(--border-mid)] text-xs uppercase tracking-wider font-bold">
                <tr>
                  <th className="px-4 py-3">Item</th>
                  <th className="px-4 py-3">Menor Preço</th>
                  <th className="px-4 py-3">Média 7d</th>
                  <th className="px-4 py-3">Anúncios</th>
                  <th className="px-4 py-3 text-right">Ação</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-soft)]">
                {itemRows.slice(0, 80).map((row) => (
                  <tr key={row.id} className="hover:bg-[var(--panel-alt)] transition">
                    <td className="px-4 py-3 flex items-center gap-3">
                      <button
                        onClick={() => api.toggleMarketFav(row.id).then(loadOverview)}
                        className={`cursor-pointer ${
                          row.fav
                            ? "text-[var(--ink-accent-amber)]"
                            : "text-[var(--ink-subtle)] hover:text-[var(--ink)]"
                        }`}
                      >
                        <Star className="w-4 h-4" />
                      </button>
                      <ItemSprite icon={row.icon} size={32} alt={row.name} />
                      <span className="font-bold text-[var(--ink)]">{row.name}</span>
                      <span className="text-[11px] text-[var(--ink-subtle)] font-mono-num">
                        #{row.id}
                      </span>
                      {row.pctDiff <= -10 && (
                        <span className="text-[11px] px-2 py-0.5 rounded bg-emerald-500/15 text-[var(--ink-accent-green)] border border-emerald-500/30 font-bold">
                          Barato {row.pctDiff.toFixed(0)}%
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3 font-mono-num text-[var(--ink-accent-amber)] font-bold">
                      {fmtCompact(row.min)}
                    </td>
                    <td className="px-4 py-3 font-mono-num text-[var(--ink-muted)]">
                      {row.avg > 0 ? fmtCompact(row.avg) : "—"}
                    </td>
                    <td className="px-4 py-3 font-mono-num text-[var(--ink-muted)] text-xs">
                      {row.ads} ({fmtCompact(row.units)} un)
                    </td>
                    <td className="px-4 py-3 text-right">
                      <button
                        onClick={() => handleOpenItem(row.id)}
                        className="ds-btn ds-btn-blue ds-btn-sm"
                      >
                        Ver anúncios
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Vitrine Tab (Pokédex Card Grid matching Mapa/Hunts) */}
      {sub === "vitrine" && (
        <div className="space-y-4">
          <div className="px-box p-4 space-y-3">
            <div className="flex items-center gap-2.5 flex-wrap text-xs">
              <div className="relative flex-1 min-w-[200px] max-w-sm">
                <Search className="w-3.5 h-3.5 text-[var(--ink-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                <input
                  value={vitrineQuery}
                  onChange={(e) => setVitrineQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") loadVitrine(0);
                  }}
                  placeholder="Buscar espécie (ex.: Charizard, Gengar)..."
                  className="ds-input w-full pl-8 pr-3 py-2 text-xs font-medium"
                />
              </div>

              <select
                value={vitrineOrder}
                onChange={(e) =>
                  setVitrineOrder(e.target.value as "baratos" | "recentes" | "caros")
                }
                className="ds-input px-2.5 py-2 text-xs font-semibold"
              >
                <option value="baratos">Mais baratos</option>
                <option value="recentes">Mais recentes</option>
                <option value="caros">Mais caros</option>
              </select>

              <select
                value={vitrineElement}
                onChange={(e) => setVitrineElement(e.target.value)}
                className="ds-input px-2.5 py-2 text-xs font-semibold"
              >
                <option value="">Todos os tipos</option>
                {TYPES.map((t) => (
                  <option key={t} value={t}>
                    {t}
                  </option>
                ))}
              </select>

              <button
                disabled={vitrineLoading || !activeBuyer}
                onClick={() => loadVitrine(0)}
                className="ds-btn ds-btn-blue"
              >
                {vitrineLoading ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Search className="w-3.5 h-3.5" />
                )}
                Pesquisar
              </button>
            </div>

            <div className="flex items-center justify-between gap-2 flex-wrap text-xs">
              <div className="flex items-center gap-2 flex-wrap">
                <label className="px-inset px-2.5 py-1.5 inline-flex items-center gap-1.5 font-semibold text-[var(--ink)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={vitrineShiny}
                    onChange={(e) => setVitrineShiny(e.target.checked)}
                  />
                  <Sparkles className="w-3.5 h-3.5 text-[var(--ink-accent-amber)]" /> Só Shiny
                </label>
                <label className="px-inset px-2.5 py-1.5 inline-flex items-center gap-1.5 font-semibold text-[var(--ink)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={vitrineP5}
                    onChange={(e) => setVitrineP5(e.target.checked)}
                  />
                  Só P5
                </label>
                <label className="px-inset px-2.5 py-1.5 inline-flex items-center gap-1.5 font-semibold text-[var(--ink)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={vitrineZMove}
                    onChange={(e) => setVitrineZMove(e.target.checked)}
                  />
                  Z-Move
                </label>
                <label className="px-inset px-2.5 py-1.5 inline-flex items-center gap-1.5 font-semibold text-[var(--ink)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={vitrineAoe}
                    onChange={(e) => setVitrineAoe(e.target.checked)}
                  />
                  TM AoE
                </label>
              </div>

              <span className="font-mono-num text-[11px] font-semibold text-[var(--ink-muted)]">
                {vitrineTotal > 0
                  ? `${vitrineTotal.toLocaleString("pt-BR")} Pokémon à venda · Página ${vitrinePage + 1}`
                  : "Clique em qualquer Pokémon para abrir a ficha completa"}
              </span>
            </div>
          </div>

          {vitrineLoading && vitrineRows.length === 0 ? (
            <div className="px-box p-8 text-center text-xs text-[var(--ink-muted)] font-medium flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-[var(--dex-red)]" />
              Carregando vitrine de Pokémon...
            </div>
          ) : vitrineRows.length === 0 ? (
            <div className="px-box p-8 text-center text-xs text-[var(--ink-muted)] font-medium">
              {activeBuyer
                ? "Nenhum Pokémon encontrado com esses filtros."
                : "Conecte pelo menos 1 conta para consultar a Vitrine Pokémon."}
            </div>
          ) : (
            <>
              <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
                {vitrineRows.map((ad, idx) => {
                  const card = extractVitrineCard(ad, moeda);
                  const gradeBg = GRADE_PILL_BG[card.faixa] || "bg-slate-600";
                  const moedaLabel = card.moeda === "orb" ? "Gemas" : "Gold";
                  return (
                    <div
                      key={String(card.id || idx)}
                      onClick={() => card.detail && setInspectedVitrine(card)}
                      className={`dex-row px-4 py-3 flex items-center justify-between gap-3 cursor-pointer ${
                        card.shiny ? "!border-amber-500/70 bg-amber-500/[0.04]" : ""
                      }`}
                    >
                      <div className="flex items-center gap-3.5 min-w-0">
                        <PokemonSprite
                          looktype={card.looktype}
                          bridgePort={bridgePort}
                          size={62}
                          shiny={card.shiny}
                          className="px-stage shrink-0"
                        />

                        <div className="min-w-0 space-y-1.5">
                          <div className="flex items-center gap-1.5 flex-wrap">
                            <span className="font-bold text-[15px] text-[var(--ink)] truncate">
                              {card.name}
                            </span>
                            <span className="font-mono-num text-[11px] font-bold bg-[#1b1f26] text-[#fde047] px-2 py-0.5 rounded">
                              Lv.{card.level}
                            </span>
                            {card.faixa && (
                              <span
                                className={`font-mono-num text-[10px] font-bold uppercase px-1.5 py-0.5 rounded text-white ${gradeBg}`}
                              >
                                {card.faixa}
                              </span>
                            )}
                            {card.potency > 0 && (
                              <span className="font-mono-num text-[10px] font-bold px-1.5 py-0.5 rounded bg-indigo-600/90 text-white">
                                P{card.potency}
                              </span>
                            )}
                            {card.shiny && (
                              <span className="text-[10px] font-bold px-1.5 py-0.5 rounded bg-amber-500 text-slate-950">
                                ✨ Shiny
                              </span>
                            )}
                            {card.tmElemental && (
                              <span className="text-[10px] font-bold px-1.5 py-0.5 rounded bg-fuchsia-600 text-white">
                                Z-Move
                              </span>
                            )}
                            {card.tmAoe && (
                              <span className="text-[10px] font-bold px-1.5 py-0.5 rounded bg-cyan-600 text-white">
                                AoE
                              </span>
                            )}
                          </div>

                          <div className="flex items-center gap-1.5 flex-wrap">
                            {card.types.slice(0, 2).map((t) => (
                              <DsTypeBadge key={t} type={t} />
                            ))}
                            {card.ivSoma > 0 && (
                              <span className="font-mono-num text-[11px] font-semibold text-[var(--ink-muted)]">
                                IV <b className="text-[var(--ink)]">{card.ivSoma}/192</b>
                              </span>
                            )}
                            {card.nota > 0 && (
                              <span className="font-mono-num text-[11px] font-semibold text-[var(--ink-muted)]">
                                · Nota <b className="text-[var(--ink)]">{card.nota.toFixed(1)}</b>
                              </span>
                            )}
                            <span className="text-[11px] text-[var(--ink-subtle)] truncate">
                              · {card.seller}
                            </span>
                          </div>
                        </div>
                      </div>

                      <div className="flex items-center gap-2.5 shrink-0">
                        <div className="text-right">
                          <div className="font-mono-num text-base font-extrabold text-[var(--ink-accent-amber)] leading-tight">
                            {fmtCompact(card.price)}
                          </div>
                          <div className="text-[10px] font-semibold text-[var(--ink-subtle)]">
                            {moedaLabel}
                          </div>
                        </div>

                        <div className="flex flex-col sm:flex-row items-end sm:items-center gap-1.5">
                          {card.detail && (
                            <button
                              onClick={(e) => {
                                e.stopPropagation();
                                setInspectedVitrine(card);
                              }}
                              title="Ver ficha completa"
                              className="ds-btn ds-btn-slate ds-btn-sm !px-2.5"
                            >
                              <Eye className="w-3.5 h-3.5" />
                            </button>
                          )}
                          <button
                            onClick={(e) => {
                              e.stopPropagation();
                              handleBuy(card.raw);
                            }}
                            className="ds-btn ds-btn-green ds-btn-sm"
                          >
                            <ShoppingCart className="w-3.5 h-3.5" /> Comprar
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>

              {/* Pagination Controls */}
              {vitrineTotal > vitrinePerPage && (
                <div className="flex items-center justify-between gap-2 pt-1 text-xs">
                  <button
                    disabled={vitrinePage <= 0 || vitrineLoading}
                    onClick={() => loadVitrine(Math.max(0, vitrinePage - 1))}
                    className="ds-btn ds-btn-slate ds-btn-sm"
                  >
                    <ChevronLeft className="w-3.5 h-3.5" /> Anterior
                  </button>
                  <span className="font-mono-num font-bold text-[var(--ink-muted)]">
                    Página {vitrinePage + 1} de{" "}
                    {Math.max(1, Math.ceil(vitrineTotal / Math.max(1, vitrinePerPage)))}
                  </span>
                  <button
                    disabled={
                      (vitrinePage + 1) * vitrinePerPage >= vitrineTotal || vitrineLoading
                    }
                    onClick={() => loadVitrine(vitrinePage + 1)}
                    className="ds-btn ds-btn-slate ds-btn-sm"
                  >
                    Próxima <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                </div>
              )}
            </>
          )}
        </div>
      )}

      {/* Tape Tab */}
      {sub === "tape" && (
        <div className="space-y-3">
          <div className="flex items-center gap-1.5 text-xs">
            {(
              [
                ["global", "Vendas Globais"],
                ["sales", "Minhas Vendas"],
                ["buys", "Minhas Compras"],
              ] as const
            ).map(([m, lbl]) => (
              <button
                key={m}
                onClick={() => setTapeMode(m)}
                className={`px-3 py-1.5 rounded-lg border ${
                  tapeMode === m
                    ? "bg-indigo-500/25 text-indigo-200 border-indigo-500/40"
                    : "bg-[#111525] text-slate-400 border-slate-800"
                }`}
              >
                {lbl}
              </button>
            ))}
          </div>
          <div className="rounded-2xl bg-[#111525] border border-slate-800 divide-y divide-slate-800/70 text-xs">
            {tapeRows.length === 0 ? (
              <div className="p-6 text-center text-slate-500">Sem registros recentes.</div>
            ) : (
              tapeRows.map((row, idx) => (
                <div key={idx} className="px-4 py-2.5 flex items-center justify-between gap-3">
                  <div className="text-white">
                    <b>{String(row.nome || row.descricao || "Item")}</b>{" "}
                    <span className="text-slate-400">×{Number(row.qtd || 1)}</span>
                  </div>
                  <div className="font-mono text-amber-300">
                    {fmtCompact(Number(row.preco || row.total || 0))}{" "}
                    {String(row.moeda || "gold")}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* Stats Tab (pokeidleguide.io — Inflation, Movers & Series SVG Charts) */}
      {sub === "stats" && (
        <div className="space-y-4">
          <div className="flex items-center justify-between flex-wrap gap-2 text-xs">
            <div className="flex items-center gap-2">
              <TrendingUp className="w-4 h-4 text-emerald-400" />
              <span className="text-slate-300">Analytics da comunidade (pokeidleguide.io):</span>
              {[7, 15, 30].map((d) => (
                <button
                  key={d}
                  onClick={() => setGuideDays(d)}
                  className={`px-2.5 py-1 rounded-lg border ${
                    guideDays === d
                      ? "bg-emerald-500/20 text-emerald-300 border-emerald-500/40"
                      : "bg-[#111525] text-slate-400 border-slate-800"
                  }`}
                >
                  {d}d
                </button>
              ))}
            </div>
            <span className="text-[11px] text-slate-500">
              Clique em qualquer item para abrir o gráfico de histórico de preços
            </span>
          </div>

          {!guideStats ? (
            <div className="rounded-2xl bg-[#111525] border border-slate-800 p-6 text-xs text-slate-400">
              Carregando dados do pokeidleguide.io...
            </div>
          ) : (
            <div className="space-y-4">
              {/* Interactive Item Price Series Chart */}
              {seriesTarget && (
                <PriceSeriesChart
                  title={seriesTarget}
                  moedaLabel={moeda === "orb" ? "Gemas" : "Gold"}
                  points={seriesPoints}
                  loading={seriesLoading}
                  onClose={() => setSeriesTarget(null)}
                />
              )}

              {/* Inflation Line/Area Chart */}
              <InflationChart
                points={parseInflation(guideStats, moeda)}
                moedaLabel={moeda === "orb" ? "Gemas" : "Gold"}
              />

              {/* Top Movers: Maiores Altas & Maiores Quedas with SVG Sparklines */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4 text-xs">
                <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 space-y-2.5">
                  <div className="font-semibold text-emerald-300 flex items-center gap-1.5">
                    <TrendingUp className="w-4 h-4" /> Maiores Altas ({guideDays}d)
                  </div>
                  {parseMovers(guideStats, moeda, "up").length === 0 ? (
                    <div className="text-slate-500 py-2">Sem altas registradas nesta moeda.</div>
                  ) : (
                    <div className="space-y-1.5">
                      {parseMovers(guideStats, moeda, "up").map((m) => (
                        <button
                          key={m.name}
                          onClick={() => loadSeries(m.name)}
                          className="w-full rounded-xl bg-[#0b0e1b] border border-slate-800 hover:border-emerald-500/40 px-3 py-2 flex items-center justify-between gap-2 text-left transition"
                        >
                          <div className="min-w-0">
                            <div className="font-medium text-white truncate">{m.name}</div>
                            <div className="text-[11px] font-mono text-slate-400">
                              {fmtCompact(m.price)} · {m.sales} vendas
                            </div>
                          </div>
                          <div className="flex items-center gap-2 shrink-0">
                            <Sparkline values={m.spark} positive />
                            <span className="font-mono font-bold text-emerald-300 w-14 text-right">
                              +{m.changePct.toFixed(1)}%
                            </span>
                          </div>
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 space-y-2.5">
                  <div className="font-semibold text-rose-300 flex items-center gap-1.5">
                    <TrendingDown className="w-4 h-4" /> Maiores Quedas ({guideDays}d)
                  </div>
                  {parseMovers(guideStats, moeda, "down").length === 0 ? (
                    <div className="text-slate-500 py-2">Sem quedas registradas nesta moeda.</div>
                  ) : (
                    <div className="space-y-1.5">
                      {parseMovers(guideStats, moeda, "down").map((m) => (
                        <button
                          key={m.name}
                          onClick={() => loadSeries(m.name)}
                          className="w-full rounded-xl bg-[#0b0e1b] border border-slate-800 hover:border-rose-500/40 px-3 py-2 flex items-center justify-between gap-2 text-left transition"
                        >
                          <div className="min-w-0">
                            <div className="font-medium text-white truncate">{m.name}</div>
                            <div className="text-[11px] font-mono text-slate-400">
                              {fmtCompact(m.price)} · {m.sales} vendas
                            </div>
                          </div>
                          <div className="flex items-center gap-2 shrink-0">
                            <Sparkline values={m.spark} positive={false} />
                            <span className="font-mono font-bold text-rose-300 w-14 text-right">
                              {m.changePct.toFixed(1)}%
                            </span>
                          </div>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </div>

              {/* Most Sold Items (clickable to open price history chart) */}
              <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 space-y-3 text-xs">
                <div className="font-semibold text-white flex items-center gap-1.5">
                  <BarChart3 className="w-4 h-4 text-amber-400" /> Mais Vendidos ({guideDays}d)
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
                  {((guideStats.maisVendidos as Record<string, unknown>[]) || [])
                    .filter((mv) => {
                      const wantM = moeda === "orb" ? "gema" : "ouro";
                      const mvM = String(mv?.moeda || "");
                      return !mvM || mvM === wantM || mvM === moeda;
                    })
                    .slice(0, 16)
                    .map((mv, i) => {
                      const nm = String(mv.nome || "?");
                      return (
                        <button
                          key={`${nm}-${i}`}
                          onClick={() => loadSeries(nm)}
                          className="rounded-xl bg-[#0b0e1b] border border-slate-800 hover:border-indigo-500/40 px-3 py-2 flex justify-between items-center text-left transition"
                        >
                          <span className="text-white font-medium truncate pr-2">{nm}</span>
                          <span className="font-mono text-amber-300 shrink-0">
                            {fmtCompact(Number(mv.mediana || mv.media || 0))} ·{" "}
                            {Number(mv.vendas || 0)} vendas
                          </span>
                        </button>
                      );
                    })}
                </div>
              </div>
            </div>
          )}
        </div>
      )}

      {/* Rules & Sniper Tab */}
      {sub === "rules" && (
        <div className="space-y-4">
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
            <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 flex items-center justify-between gap-4">
              <div>
                <div className="text-sm font-semibold text-white flex items-center gap-2">
                  <Crosshair className="w-4 h-4 text-rose-400" /> Sniper Multi-Conta
                </div>
                <p className="text-xs text-slate-400 mt-0.5">
                  Dispara em <code>compravelEm + 20ms</code>, respeita orçamento diário e nunca compra das próprias contas.
                </p>
              </div>
              <button
                onClick={handleToggleSniper}
                className={`px-4 py-2 rounded-xl text-xs font-bold transition shrink-0 ${
                  sniperEnabled
                    ? "bg-emerald-500 text-slate-950"
                    : "bg-slate-800 text-slate-300 border border-slate-700"
                }`}
              >
                {sniperEnabled ? "SNIPER: ON" : "SNIPER: OFF"}
              </button>
            </div>

            <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 flex items-center justify-between gap-3 text-xs">
              <div>
                <div className="text-sm font-semibold text-white flex items-center gap-2">
                  <Bell className="w-4 h-4 text-amber-400" /> Alerta de Venda (Item Raro)
                </div>
                <p className="text-slate-400 mt-0.5">
                  Avisa no Discord quando um item raro do seu inventário estiver caro acima da média 7d.
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <div className="flex items-center gap-1">
                  <span className="text-slate-400">+</span>
                  <input
                    type="number"
                    min={5}
                    max={500}
                    value={sellPctDraft}
                    onChange={(e) => setSellPctDraft(Number(e.target.value))}
                    onBlur={() =>
                      settings.marketSellAlert &&
                      handleToggleSellAlert(true, sellPctDraft)
                    }
                    className="w-16 rounded-lg bg-[#0b0e1b] border border-slate-700 px-2 py-1.5 text-amber-300 font-mono text-center"
                  />
                  <span className="text-slate-400">%</span>
                </div>
                <button
                  onClick={() =>
                    handleToggleSellAlert(!settings.marketSellAlert, sellPctDraft)
                  }
                  className={`px-3 py-2 rounded-xl font-bold transition ${
                    settings.marketSellAlert
                      ? "bg-amber-500 text-slate-950"
                      : "bg-slate-800 text-slate-300 border border-slate-700"
                  }`}
                >
                  {settings.marketSellAlert ? "ON" : "OFF"}
                </button>
              </div>
            </div>
          </div>

          {/* Add Rule Form (Item or Pokémon + % below avg) */}
          <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 space-y-3 text-xs">
            <div className="flex items-center justify-between flex-wrap gap-2">
              <div className="flex items-center gap-1.5">
                <button
                  onClick={() => setNewTarget("item")}
                  className={`px-3 py-1 rounded-lg border font-medium ${
                    newTarget === "item"
                      ? "bg-indigo-500/25 text-indigo-200 border-indigo-500/40"
                      : "bg-[#0b0e1b] text-slate-400 border-slate-800"
                  }`}
                >
                  Regra de Item
                </button>
                <button
                  onClick={() => setNewTarget("pokemon")}
                  className={`px-3 py-1 rounded-lg border font-medium ${
                    newTarget === "pokemon"
                      ? "bg-indigo-500/25 text-indigo-200 border-indigo-500/40"
                      : "bg-[#0b0e1b] text-slate-400 border-slate-800"
                  }`}
                >
                  Regra de Pokémon
                </button>
              </div>
              <div className="flex items-center gap-2">
                <span className="text-slate-400">Ação:</span>
                <select
                  value={newRuleKind}
                  onChange={(e) => setNewRuleKind(e.target.value as "alert" | "snipe")}
                  className="rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-1.5 text-white"
                >
                  <option value="alert">Alerta Discord</option>
                  <option value="snipe">Sniper (Compra)</option>
                </select>
              </div>
            </div>

            {newTarget === "item" ? (
              <div className="grid grid-cols-2 md:grid-cols-6 gap-2.5 items-end">
                <div>
                  <label className="block text-slate-400 mb-1">Item ID</label>
                  <input
                    type="number"
                    value={newItemId}
                    onChange={(e) => setNewItemId(Number(e.target.value))}
                    className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white font-mono"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Nome</label>
                  <input
                    value={newItemName}
                    onChange={(e) => setNewItemName(e.target.value)}
                    className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Preço Máx ({moeda})</label>
                  <input
                    type="number"
                    value={newMaxPrice}
                    onChange={(e) => setNewMaxPrice(Number(e.target.value))}
                    className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-amber-300 font-mono"
                  />
                </div>
                <div>
                  <label
                    className="block text-slate-400 mb-1"
                    title="Dispara quando o preço estiver X% abaixo da média de 7 dias (opcional)"
                  >
                    % Abaixo Média 7d
                  </label>
                  <input
                    type="number"
                    min={0}
                    max={95}
                    value={newPctBelow}
                    onChange={(e) => setNewPctBelow(Number(e.target.value))}
                    placeholder="0 = desativado"
                    className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-emerald-300 font-mono"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Orçamento/dia</label>
                  <input
                    type="number"
                    disabled={newRuleKind !== "snipe"}
                    value={newBudget}
                    onChange={(e) => setNewBudget(Number(e.target.value))}
                    className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white font-mono disabled:opacity-40"
                  />
                </div>
                <button
                  onClick={handleAddRule}
                  className="px-3 py-2 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold inline-flex items-center justify-center gap-1"
                >
                  <Plus className="w-4 h-4" /> Criar
                </button>
              </div>
            ) : (
              <div className="space-y-2.5">
                <div className="grid grid-cols-2 md:grid-cols-6 gap-2.5 items-end">
                  <div className="col-span-2">
                    <label className="block text-slate-400 mb-1">Espécie / Busca (vazio = qualquer)</label>
                    <input
                      value={newPokeQuery}
                      onChange={(e) => setNewPokeQuery(e.target.value)}
                      placeholder="Ex.: Gengar, Dragonite..."
                      className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Preço Máx ({moeda})</label>
                    <input
                      type="number"
                      value={newMaxPrice}
                      onChange={(e) => setNewMaxPrice(Number(e.target.value))}
                      className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-amber-300 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">IV Mín (0–192)</label>
                    <input
                      type="number"
                      min={0}
                      max={192}
                      value={newMinIv}
                      onChange={(e) => setNewMinIv(Number(e.target.value))}
                      className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Nível Mín</label>
                    <input
                      type="number"
                      min={0}
                      value={newMinLevel}
                      onChange={(e) => setNewMinLevel(Number(e.target.value))}
                      className="w-full rounded-lg bg-[#0b0e1b] border border-slate-700 px-2.5 py-2 text-white font-mono"
                    />
                  </div>
                  <button
                    onClick={handleAddRule}
                    className="px-3 py-2 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold inline-flex items-center justify-center gap-1"
                  >
                    <Plus className="w-4 h-4" /> Criar
                  </button>
                </div>
                <div className="flex flex-wrap items-center gap-3 text-slate-300">
                  <label className="inline-flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={newOnlyShiny}
                      onChange={(e) => setNewOnlyShiny(e.target.checked)}
                    />
                    Só Shiny
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={newOnlyP5}
                      onChange={(e) => setNewOnlyP5(e.target.checked)}
                    />
                    Só Potência P5
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={newOnlyZMove}
                      onChange={(e) => setNewOnlyZMove(e.target.checked)}
                    />
                    Com Z-Move Elemental
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={newOnlyTmAoe}
                      onChange={(e) => setNewOnlyTmAoe(e.target.checked)}
                    />
                    Com TM AoE
                  </label>
                  {newRuleKind === "snipe" && (
                    <div className="flex items-center gap-1.5 ml-auto">
                      <span className="text-slate-400">Orçamento/dia:</span>
                      <input
                        type="number"
                        value={newBudget}
                        onChange={(e) => setNewBudget(Number(e.target.value))}
                        className="w-28 rounded-lg bg-[#0b0e1b] border border-slate-700 px-2 py-1 text-white font-mono"
                      />
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>

          {/* Rules List */}
          <div className="space-y-2 text-xs">
            {rules.map((r) => (
              <div
                key={r.id}
                className="rounded-xl bg-[#111525] border border-slate-800 px-4 py-3 flex items-center justify-between gap-2"
              >
                <div className="flex items-center gap-3 min-w-0">
                  {r.kind === "snipe" ? (
                    <Crosshair className="w-4 h-4 text-rose-400 shrink-0" />
                  ) : (
                    <Bell className="w-4 h-4 text-sky-400 shrink-0" />
                  )}
                  <div className="min-w-0">
                    <div className="font-semibold text-white flex items-center gap-1.5 flex-wrap">
                      <span className="text-[10px] uppercase px-1.5 py-0.5 rounded bg-slate-800 text-slate-300">
                        {r.spec.target === "pokemon" ? "Pokémon" : "Item"}
                      </span>
                      <span>{formatRuleTitle(r)}</span>
                      {r.spec.maxPrice > 0 && (
                        <span className="text-amber-300 font-mono">
                          ≤ {fmtCompact(r.spec.maxPrice)} {r.spec.moeda}
                        </span>
                      )}
                      {r.spec.maxPctBelow && r.spec.maxPctBelow > 0 ? (
                        <span className="text-emerald-300 font-mono">
                          (-{r.spec.maxPctBelow}% média 7d)
                        </span>
                      ) : null}
                    </div>
                    <div className="text-slate-500">
                      {r.kind === "snipe"
                        ? `Orçamento diário: ${fmtCompact(r.spec.dailyBudget)} · Gasto: ${fmtCompact(r.spent)}`
                        : "Alerta no Discord"}
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-2 shrink-0">
                  <button
                    onClick={() => api.toggleMarketRule(r.id).then(loadRules)}
                    className={`px-2.5 py-1 rounded-lg ${
                      r.enabled
                        ? "bg-emerald-500/20 text-emerald-300"
                        : "bg-slate-800 text-slate-500"
                    }`}
                  >
                    {r.enabled ? "Ativa" : "Pausada"}
                  </button>
                  <button
                    onClick={() => api.deleteMarketRule(r.id).then(loadRules)}
                    className="p-1.5 rounded-lg bg-rose-500/15 text-rose-300"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>

          {/* Market Execution Log */}
          {logs.length > 0 && (
            <div className="rounded-2xl bg-[#111525] border border-slate-800 p-4 space-y-2 text-xs">
              <div className="font-semibold text-slate-300">Log de Alertas & Sniper</div>
              <div className="max-h-52 overflow-y-auto space-y-1">
                {logs.map((l) => (
                  <div key={l.id} className="flex justify-between gap-2 text-slate-300">
                    <span className="truncate">{l.text}</span>
                    <span className="font-mono text-[10px] text-slate-500 shrink-0">
                      {new Date(l.ts * 1000).toLocaleTimeString("pt-BR")}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Auto-Sell & Auto-Reprice */}
      {sub === "autosell" && (
        <MarketAutoSellTab
          accounts={accounts}
          settings={settings}
          defaultMoeda={moeda}
          itemsMeta={itemsMeta}
          resumo={resumo}
          medias={medias}
          sellRules={sellRules}
          logs={logs}
          onSettingsChange={onSettingsChange}
          onRulesReload={loadRules}
          onToast={onToast}
        />
      )}

      {/* Mine / Read-only Gem Wallet / Fee Calculator */}
      {sub === "mine" && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 text-xs">
          <div className="px-box p-4 space-y-3">
            <div className="font-bold text-[var(--ink)] flex items-center gap-2">
              <Wallet className="w-4 h-4 text-[var(--ink-accent-fuchsia)]" /> Carteira de Gemas (Somente Leitura)
            </div>
            <p className="text-[var(--ink-muted)] font-medium">
              Por segurança, saques de Gemas e envios de Coins são feitos exclusivamente dentro do jogo oficial.
            </p>
            <div className="px-inset p-3 font-mono-num">
              Saldo:{" "}
              <b className="text-[var(--ink-accent-fuchsia)]">
                {fmtCompact(Number(wallet?.saldo || activeBuyer?.orbs || 0))}
              </b>{" "}
              Gemas
            </div>
            <div className="flex items-center justify-between pt-2">
              <span className="font-bold text-[var(--ink)]">
                Meus Anúncios ({myListings.length})
              </span>
              {activeBuyer && (
                <button
                  type="button"
                  onClick={() => refreshMyListings(activeBuyer.id)}
                  className="ds-btn ds-btn-slate ds-btn-sm !px-2"
                  title="Recarregar meus anúncios"
                >
                  <RefreshCw className="w-3.5 h-3.5" />
                </button>
              )}
            </div>
            <div className="space-y-1.5 max-h-72 overflow-y-auto">
              {myListings.length === 0 ? (
                <div className="px-inset px-3 py-2 text-[var(--ink-muted)] font-medium">
                  Nenhum anúncio aberto nesta conta.
                </div>
              ) : (
                myListings.map((a, i) => {
                  const adId = Number(a.id || 0);
                  const qty = Number(a.qtd || 1);
                  const price = Number(a.preco || 0);
                  const adMoeda: "gold" | "orb" = a.moeda === "orb" ? "orb" : "gold";
                  const ficha = a.ficha as Record<string, unknown> | undefined;
                  const label = String(
                    a.nome || a.descricao || ficha?.nome || `Anúncio #${adId}`
                  );
                  const editableTime = formatEditableAt(a.editavelEm);
                  const isShinyPk = a.tipo === "pokemon" && Boolean(ficha?.shiny);
                  return (
                    <div
                      key={adId || i}
                      className="px-inset px-3 py-2 flex items-center justify-between gap-2"
                    >
                      <div className="min-w-0">
                        <div className="font-bold text-[var(--ink)] truncate">
                          {qty > 1 ? `${qty}× ` : ""}
                          {label}
                        </div>
                        <div className="text-[11px] font-mono-num text-[var(--ink-accent-amber)] flex items-center gap-2 flex-wrap">
                          <span>
                            {fmtCompact(price)} {adMoeda === "orb" ? "Gemas" : "Gold"}
                          </span>
                          {editableTime && (
                            <span className="text-[10px] text-[var(--ink-subtle)]">
                              · editável: {editableTime}
                            </span>
                          )}
                        </div>
                      </div>
                      {adId > 0 && activeBuyer && (
                        <div className="flex items-center gap-1 shrink-0">
                          <button
                            type="button"
                            onClick={() =>
                              setEditingListing({
                                id: adId,
                                label,
                                price,
                                moeda: adMoeda,
                                shinyPokemon: isShinyPk,
                              })
                            }
                            title="Editar preço"
                            className="ds-btn ds-btn-blue ds-btn-sm !px-2"
                          >
                            <Pencil className="w-3 h-3" />
                          </button>
                          <button
                            type="button"
                            onClick={() => setCancelingListing({ id: adId, label })}
                            title="Cancelar anúncio"
                            className="ds-btn ds-btn-red ds-btn-sm !px-2"
                          >
                            <Trash2 className="w-3 h-3" />
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          </div>

          <div className="px-box p-4 space-y-3">
            <div className="font-bold text-[var(--ink)] flex items-center gap-2">
              <Calculator className="w-4 h-4 text-[var(--ink-accent-amber)]" /> Calculadora de Comissão
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                  Preço de Venda
                </label>
                <input
                  type="number"
                  value={calcPrice}
                  onChange={(e) => setCalcPrice(Number(e.target.value))}
                  className="ds-input w-full px-3 py-2 font-mono-num"
                />
              </div>
              <div>
                <label className="block text-[var(--ink-muted)] font-semibold mb-1">Taxa (%)</label>
                <input
                  type="number"
                  value={calcFeePct}
                  onChange={(e) => setCalcFeePct(Number(e.target.value))}
                  className="ds-input w-full px-3 py-2 font-mono-num"
                />
              </div>
            </div>
            <div className="px-inset p-3 space-y-1 font-mono-num">
              <div className="flex justify-between">
                <span className="text-[var(--ink-muted)]">Taxa:</span>
                <span className="text-rose-500 font-bold">
                  -{fmtCompact(Math.round((calcPrice * calcFeePct) / 100))}
                </span>
              </div>
              <div className="flex justify-between text-sm">
                <span className="text-[var(--ink)] font-semibold">Você recebe:</span>
                <span className="text-[var(--ink-accent-green)] font-bold">
                  {fmtCompact(Math.round(calcPrice * (1 - calcFeePct / 100)))}
                </span>
              </div>
            </div>
          </div>
        </div>
      )}

      {sub === "shinysniper" && (
        <ShinySniperTab
          settings={settings}
          onSettingsChange={onSettingsChange}
          onToast={onToast}
        />
      )}

      {/* Item Listings Modal (Headless UI DsDialog) */}
      <DsDialog
        open={Boolean(openItem)}
        onClose={() => setOpenItem(null)}
        maxWidthClass="max-w-lg"
      >
        {openItem && (
          <div className="border-[3px] border-[var(--border-dark)] rounded-xl overflow-hidden bg-[var(--panel-bg)] text-[var(--ink)] shadow-2xl">
            <div className="bg-gradient-to-b from-[#66b6f6] via-[#3688d0] to-[#205c96] border-b-[3px] border-[var(--border-dark)] px-4 py-2.5 flex justify-between items-center gap-2">
              <h3 className="ds-ribbon-pill text-white">
                <ItemSprite icon={itemsMeta[String(openItem.id)]?.icon} size={20} />
                <span className="truncate">
                  {itemsMeta[String(openItem.id)]?.name || `Item #${openItem.id}`} ({moeda})
                </span>
              </h3>
              <button
                onClick={() => setOpenItem(null)}
                className="ds-btn ds-btn-red ds-btn-sm !px-2"
                title="Fechar"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
            <div className="p-4 max-h-80 overflow-y-auto space-y-2 text-xs">
              {openItem.listings.map((ad, idx) => (
                <div
                  key={String(ad.id || idx)}
                  className="px-inset px-3 py-2 flex items-center justify-between gap-2"
                >
                  <div>
                    <div className="font-pixel text-[11px] text-[var(--ink-accent-amber)]">
                      {fmtCompact(Number(ad.preco || 0))} {moeda}{" "}
                      <span className="text-[var(--ink-muted)]">×{Number(ad.qtd || 1)}</span>
                    </div>
                    <div className="text-[11px] font-semibold text-[var(--ink-muted)]">
                      Vendedor: {String(ad.vendedor || "?")}
                    </div>
                  </div>
                  <button
                    onClick={() => handleBuy(ad)}
                    className="ds-btn ds-btn-green ds-btn-sm"
                  >
                    Comprar
                  </button>
                </div>
              ))}
            </div>
          </div>
        )}
      </DsDialog>

      {inspectedVitrine && inspectedVitrine.detail && (
        <PokemonSheetModal
          sheet={inspectedVitrine.detail}
          bridgePort={bridgePort}
          listing={buildListingFromVitrine(inspectedVitrine)}
          buying={buyingMarket}
          onBuy={() => {
            const raw = inspectedVitrine.raw;
            setInspectedVitrine(null);
            handleBuy(raw);
          }}
          onClose={() => setInspectedVitrine(null)}
        />
      )}

      <DsConfirmDialog
        open={Boolean(pendingBuy)}
        title={`Comprar anúncio #${pendingBuy?.id || ""}?`}
        description={`Comprar ${pendingBuy?.qty || 1}× por ${fmtCompact(pendingBuy?.price || 0)} ${moeda} usando ${activeBuyer?.nick || ""}?`}
        confirmLabel="Confirmar Compra"
        tone="primary"
        busy={buyingMarket}
        onConfirm={handleConfirmBuy}
        onClose={() => setPendingBuy(null)}
      />

      {/* Manual Edit Listing Price Dialog */}
      <DsDialog
        open={Boolean(editingListing)}
        onClose={() => !listingActionBusy && setEditingListing(null)}
        maxWidthClass="max-w-md"
      >
        {editingListing && (
          <div className="px-box overflow-hidden text-[var(--ink)] shadow-2xl">
            <div className="bg-gradient-to-b from-[#2563eb] to-[#1d4ed8] border-b-[1.5px] border-[#1b1f26] px-4 py-3 flex items-center justify-between gap-2">
              <span className="font-bold text-sm text-white truncate">
                Editar Anúncio #{editingListing.id}
              </span>
              <button
                type="button"
                disabled={listingActionBusy}
                onClick={() => setEditingListing(null)}
                className="ds-btn ds-btn-red ds-btn-sm !px-2"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
            <div className="p-4 space-y-3 text-xs">
              <div className="font-bold text-[var(--ink)]">{editingListing.label}</div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-[var(--ink-muted)] font-semibold mb-1">
                    Novo Preço Unitário
                  </label>
                  <input
                    type="number"
                    min={2}
                    value={editingListing.price}
                    onChange={(e) =>
                      setEditingListing({ ...editingListing, price: Number(e.target.value) })
                    }
                    className="ds-input w-full px-2.5 py-1.5 font-mono-num"
                  />
                </div>
                <div>
                  <label className="block text-[var(--ink-muted)] font-semibold mb-1">Moeda</label>
                  <select
                    value={editingListing.shinyPokemon ? "orb" : editingListing.moeda}
                    disabled={editingListing.shinyPokemon}
                    onChange={(e) =>
                      setEditingListing({
                        ...editingListing,
                        moeda: e.target.value as "gold" | "orb",
                      })
                    }
                    className="ds-input w-full px-2.5 py-1.5 font-semibold disabled:opacity-60"
                  >
                    <option value="gold">Ouro (Gold)</option>
                    <option value="orb">Gemas (Orbs)</option>
                  </select>
                </div>
              </div>
              <div className="flex items-center justify-end gap-2 pt-2">
                <button
                  type="button"
                  disabled={listingActionBusy}
                  onClick={() => setEditingListing(null)}
                  className="ds-btn ds-btn-slate ds-btn-sm"
                >
                  Voltar
                </button>
                <button
                  type="button"
                  disabled={listingActionBusy}
                  onClick={handleConfirmEditListing}
                  className="ds-btn ds-btn-green ds-btn-sm"
                >
                  {listingActionBusy ? "Salvando..." : "Salvar Preço"}
                </button>
              </div>
            </div>
          </div>
        )}
      </DsDialog>

      <DsConfirmDialog
        open={Boolean(cancelingListing)}
        title={`Cancelar anúncio #${cancelingListing?.id || ""}?`}
        description={`Remover "${cancelingListing?.label || ""}" do mercado usando ${activeBuyer?.nick || ""}? O item ou Pokémon voltará para sua conta.`}
        confirmLabel="Cancelar Anúncio"
        tone="danger"
        busy={listingActionBusy}
        onConfirm={handleConfirmCancelListing}
        onClose={() => setCancelingListing(null)}
      />
    </div>
  );
}
