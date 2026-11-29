--!nonstrict
-- PokeMngr floating Pokédex card panel (diego/poke-mngr:pokedex).

local connected = noctalia.state.get("poke.connected") == true
local errText = noctalia.state.get("poke.error") or ""
local status = nil

local function decodeStatus(raw)
  if type(raw) ~= "string" or #raw == 0 then
    return nil
  end
  local ok, data = pcall(noctalia.json.decode, raw)
  if ok and type(data) == "table" then
    return data
  end
  return nil
end

local function fmtCompact(n)
  n = tonumber(n) or 0
  if n >= 1000000000 then
    return string.format("%.1fB", n / 1000000000)
  elseif n >= 1000000 then
    return string.format("%.1fM", n / 1000000)
  elseif n >= 1000 then
    return string.format("%.1fk", n / 1000)
  end
  return tostring(math.floor(n))
end

local function sendCmd(path, toast)
  noctalia.state.set("poke.cmd", noctalia.json.encode({
    nonce = noctalia.nowMs(),
    method = "POST",
    path = path,
    toast = toast,
  }))
end

local function triggerRefresh()
  noctalia.state.set("poke.cmd", noctalia.json.encode({
    nonce = noctalia.nowMs(),
    refresh = true,
  }))
end

local function stateMeta(acc)
  local st = acc.state or "DISCONNECTED"
  if st == "ONLINE" then
    return "ONLINE", "#22c55e"
  elseif st == "PAUSED_COOLDOWN" then
    return "COOLDOWN", "#f59e0b"
  elseif st == "BLOCKED" then
    return "BLOQUEADA", "error"
  elseif st == "CONNECTING" or st == "AUTHENTICATING" then
    return "CONECTANDO", "secondary"
  end
  return "OFFLINE", "outline"
end

local function metricChip(label, value, accentColor)
  return ui.column({
    flexGrow = 1,
    fill = "surface_container",
    radius = 8,
    paddingH = 8,
    paddingV = 6,
    gap = 2,
    border = "outline_variant/0.5",
    borderWidth = 1,
    align = "start",
  }, {
    ui.label({ text = label, fontSize = 10, color = "on_surface_variant", fontWeight = "medium" }),
    ui.label({ text = value, fontSize = 13, color = accentColor, fontWeight = "bold" }),
  })
end

local function renderAccountCard(acc)
  local badgeText, badgeColor = stateMeta(acc)
  local hp = tonumber(acc.pokemonHp) or 0
  local maxHp = tonumber(acc.pokemonMaxHp) or 0
  local hpRatio = (maxHp > 0) and math.max(0, math.min(1, hp / maxHp)) or 0
  local hpColor = "#22c55e"
  if hpRatio < 0.25 then
    hpColor = "#ef4444"
  elseif hpRatio < 0.55 then
    hpColor = "#f59e0b"
  end

  local pokeLabel = "Sem Pokémon ativo"
  if type(acc.pokemonName) == "string" and #acc.pokemonName > 0 then
    local prefix = (acc.pokemonShiny == true) and "★ " or ""
    pokeLabel = `{prefix}{acc.pokemonName} · Lv {acc.pokemonLevel or 0}`
  end

  local huntLabel = "Sem hunt"
  if type(acc.huntName) == "string" and #acc.huntName > 0 then
    huntLabel = acc.huntName
  elseif type(acc.huntSlug) == "string" and #acc.huntSlug > 0 then
    huntLabel = acc.huntSlug
  end

  local rows = {
    -- Top row: LED + Nick + Level + State Pill
    ui.row({ gap = 8, align = "center" }, {
      ui.box({ width = 9, height = 9, radius = 5, fill = badgeColor }),
      ui.label({
        text = `{acc.nick or "Conta"}  Lv {acc.level or 0}`,
        fontSize = 13,
        fontWeight = "bold",
        color = "on_surface",
        flexGrow = 1,
      }),
      ui.row({
        fill = `{badgeColor}/0.18`,
        radius = 6,
        paddingH = 6,
        paddingV = 2,
        align = "center",
      }, {
        ui.label({ text = badgeText, fontSize = 9, fontWeight = "bold", color = badgeColor }),
      }),
    }),
  }

  if acc.state == "ONLINE" then
    table.insert(rows, ui.row({ gap = 8, align = "center" }, {
      ui.label({
        text = pokeLabel,
        fontSize = 11,
        color = acc.pokemonShiny and "tertiary" or "on_surface",
        fontWeight = "medium",
        flexGrow = 1,
      }),
      ui.label({
        text = huntLabel,
        fontSize = 11,
        color = "on_surface_variant",
        maxLines = 1,
      }),
    }))

    if maxHp > 0 then
      table.insert(rows, ui.progress({
        height = 5,
        progress = hpRatio,
        fill = hpColor,
        track = "surface_container_highest",
        radius = 3,
      }))
    end

    local stockParts = {}
    if (tonumber(acc.ballStock) or 0) > 0 or (type(acc.ballName) == "string" and #acc.ballName > 0) then
      table.insert(stockParts, `Bola: {acc.ballStock or 0}`)
    end
    if (tonumber(acc.potionStock) or 0) > 0 or (type(acc.potionName) == "string" and #acc.potionName > 0) then
      table.insert(stockParts, `Poção: {acc.potionStock or 0}`)
    end
    local stockText = (#stockParts > 0) and table.concat(stockParts, " · ") or ""

    local footerRow = {
      ui.label({
        text = `{fmtCompact(acc.goldPerHour)}g/h · {fmtCompact(acc.xpPerHour)} xp/h`,
        fontSize = 10,
        color = "on_surface_variant",
        flexGrow = 1,
      }),
    }
    if #stockText > 0 then
      table.insert(footerRow, ui.label({ text = stockText, fontSize = 10, color = "secondary" }))
    end
    if acc.passCanClaim == true then
      local accId = acc.id
      table.insert(footerRow, ui.button({
        text = "Passe",
        glyph = "gift",
        fontSize = 10,
        glyphSize = 11,
        controlSize = "sm",
        variant = "primary",
        onClick = function()
          sendCmd(`/api/accounts/{accId}/claim-pass`, `Passe resgatado ({acc.nick})`)
        end,
      }))
    end
    table.insert(rows, ui.row({ gap = 6, align = "center" }, footerRow))
  else
    local reason = acc.blockDetail or acc.lastReason or "Desconectada"
    local accId = acc.id
    table.insert(rows, ui.row({ gap = 8, align = "center" }, {
      ui.label({
        text = reason,
        fontSize = 11,
        color = "on_surface_variant",
        flexGrow = 1,
        maxLines = 2,
      }),
      ui.button({
        text = "Reconectar",
        glyph = "refresh",
        fontSize = 10,
        glyphSize = 11,
        controlSize = "sm",
        variant = "secondary",
        onClick = function()
          sendCmd(`/api/accounts/{accId}/restart`, `Reconectando {acc.nick}...`)
        end,
      }),
    }))
  end

  return ui.column({
    key = `acc-{acc.id}`,
    fill = "surface_container_low",
    radius = 10,
    padding = 10,
    gap = 6,
    border = (acc.state == "BLOCKED") and "error/0.7" or "outline_variant/0.5",
    borderWidth = 1,
  }, rows)
end

local function render()
  local online = (type(status) == "table") and (tonumber(status.online) or 0) or 0
  local total = (type(status) == "table") and (tonumber(status.total) or 0) or 0
  local hasAlert = (type(status) == "table") and (status.hasAlert == true)
  local passesReady = (type(status) == "table") and (tonumber(status.passesReady) or 0) or 0
  local openDecks = (type(status) == "table") and (tonumber(status.openDecks) or 0) or 0

  -- Iconic Pokédex Hardware Header
  local lensColor = connected and (hasAlert and "#fbbf24" or "#38bdf8") or "#64748b"
  local header = ui.row({
    fill = "primary",
    radius = 12,
    paddingH = 12,
    paddingV = 10,
    gap = 10,
    align = "center",
  }, {
    ui.box({
      width = 26,
      height = 26,
      radius = 13,
      fill = lensColor,
      border = "on_primary",
      borderWidth = 2,
    }),
    ui.column({ flexGrow = 1, gap = 2 }, {
      ui.row({ gap = 6, align = "center" }, {
        ui.label({ text = "POKÉDEX", fontSize = 14, fontWeight = "bold", color = "on_primary" }),
        ui.box({ width = 7, height = 7, radius = 4, fill = hasAlert and "#ef4444" or "#ef4444/0.45" }),
        ui.box({ width = 7, height = 7, radius = 4, fill = (passesReady > 0) and "#facc15" or "#facc15/0.45" }),
        ui.box({ width = 7, height = 7, radius = 4, fill = (connected and online > 0) and "#4ade80" or "#4ade80/0.40" }),
      }),
      ui.label({
        text = connected and `DEX-OS · {online}/{total} ONLINE` or "DEX-OS · OFFLINE",
        fontSize = 10,
        fontWeight = "semibold",
        color = "on_primary/0.85",
      }),
    }),
    ui.button({
      glyph = "refresh",
      glyphSize = 14,
      variant = "ghost",
      tooltip = "Atualizar agora",
      onClick = function()
        triggerRefresh()
      end,
    }),
    ui.button({
      glyph = "x",
      glyphSize = 14,
      variant = "ghost",
      tooltip = "Fechar",
      onClick = function()
        panel.close()
      end,
    }),
  })

  if not connected or type(status) ~= "table" then
    panel.render(ui.column({ flexGrow = 1, gap = 12 }, {
      header,
      ui.column({
        flexGrow = 1,
        fill = "surface_container",
        radius = 12,
        padding = 20,
        gap = 8,
        align = "center",
        justify = "center",
      }, {
        ui.glyph({ name = "pokeball-off", size = 32, color = "outline" }),
        ui.label({ text = "PokeMngr desconectado", fontSize = 14, fontWeight = "bold", color = "on_surface" }),
        ui.label({
          text = (#errText > 0) and errText or "Abra o PokeMngr com a API local ativada em 127.0.0.1:47890.",
          fontSize = 11,
          color = "on_surface_variant",
          textAlign = "center",
        }),
        ui.button({
          text = "Tentar novamente",
          glyph = "refresh",
          variant = "primary",
          controlSize = "sm",
          onClick = function()
            triggerRefresh()
          end,
        }),
      }),
    }))
    return
  end

  local shiniesCaught = tonumber(status.sessionShiniesCaught) or 0
  local shiniesSeen = tonumber(status.sessionShiniesSeen) or 0

  -- Summary LCD Metrics
  local metrics = ui.row({ gap = 6 }, {
    metricChip("OURO/H", fmtCompact(status.totalGoldPerHour), "tertiary"),
    metricChip("XP/H", fmtCompact(status.totalXpPerHour), "secondary"),
    metricChip("SHINIES", `{shiniesCaught}/{shiniesSeen}`, shiniesSeen > 0 and "tertiary" or "on_surface"),
    metricChip("PASSES", tostring(passesReady), passesReady > 0 and "primary" or "on_surface"),
  })

  -- Account list
  local accountCards = {}
  local accounts = type(status.accounts) == "table" and status.accounts or {}
  if #accounts == 0 then
    table.insert(accountCards, ui.label({
      text = "Nenhuma conta cadastrada no PokeMngr.",
      fontSize = 12,
      color = "on_surface_variant",
    }))
  else
    for _, acc in ipairs(accounts) do
      table.insert(accountCards, renderAccountCard(acc))
    end
  end

  -- Footer quick actions
  local footerBtns = {}
  if passesReady > 0 then
    table.insert(footerBtns, ui.button({
      text = `Passes ({passesReady})`,
      glyph = "gift",
      controlSize = "sm",
      variant = "primary",
      flexGrow = 1,
      onClick = function()
        sendCmd("/api/pass/claim-all", "Resgatando todos os passes...")
      end,
    }))
  end
  if status.desktopAvailable == true then
    table.insert(footerBtns, ui.button({
      text = (openDecks > 0) and `Fechar Deck ({openDecks})` or "Deck",
      glyph = (openDecks > 0) and "eye-off" or "device-gamepad-2",
      controlSize = "sm",
      variant = "secondary",
      onClick = function()
        if openDecks > 0 then
          sendCmd("/api/deck/close", "Telas do Deck fechadas")
        else
          sendCmd("/api/deck/open", "Abrindo telas do Deck...")
        end
      end,
    }))
    table.insert(footerBtns, ui.button({
      text = "Abrir App",
      glyph = "external-link",
      controlSize = "sm",
      variant = "outline",
      flexGrow = (passesReady == 0) and 1 or nil,
      onClick = function()
        sendCmd("/api/window/show", nil)
        panel.close()
      end,
    }))
  end

  local body = {
    header,
    metrics,
    ui.scroll({ flexGrow = 1, gap = 8 }, accountCards),
  }
  if #footerBtns > 0 then
    table.insert(body, ui.row({ gap = 6 }, footerBtns))
  end

  panel.render(ui.column({ flexGrow = 1, gap = 10 }, body))
end

status = decodeStatus(noctalia.state.get("poke.status_json"))

noctalia.state.watch("poke.connected", function(v)
  connected = v == true
  render()
end)

noctalia.state.watch("poke.error", function(v)
  errText = type(v) == "string" and v or ""
  render()
end)

noctalia.state.watch("poke.status_json", function(v)
  status = decodeStatus(v)
  render()
end)

function onOpen()
  triggerRefresh()
  render()
end

render()
