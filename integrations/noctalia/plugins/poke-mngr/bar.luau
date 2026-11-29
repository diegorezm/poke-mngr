--!nonstrict
-- PokeMngr bar widget: compact Pokédex pill for horizontal or vertical bars.
-- Click toggles the floating Pokédex card panel (diego/poke-mngr:pokedex).

local PANEL_ID = "diego/poke-mngr:pokedex"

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
  if n >= 1000000 then
    return string.format("%.1fM", n / 1000000)
  elseif n >= 1000 then
    return string.format("%.1fk", n / 1000)
  end
  return tostring(math.floor(n))
end

local function render()
  local showCounts = noctalia.getConfig("show_counts") ~= false
  local vertical = barWidget.isVertical()

  if not connected or type(status) ~= "table" then
    local container = vertical and ui.column or ui.row
    local children = {
      ui.glyph({ name = "pokeball", size = 15, color = "outline" }),
    }
    if showCounts and not vertical then
      table.insert(children, ui.label({ text = "OFF", fontSize = 11, color = "outline", fontWeight = "semibold" }))
    end
    barWidget.render(container({ gap = 4, align = "center" }, children))
    barWidget.setTooltip({
      { key = "PokeMngr", value = (#errText > 0) and errText or "Offline" },
      { key = "Clique", value = "Abrir card Pokédex" },
    })
    return
  end

  local online = tonumber(status.online) or 0
  local total = tonumber(status.total) or 0
  local hasAlert = status.hasAlert == true
  local passesReady = tonumber(status.passesReady) or 0
  local shiniesCaught = tonumber(status.sessionShiniesCaught) or 0
  local shiniesSeen = tonumber(status.sessionShiniesSeen) or 0

  local role = "primary"
  if hasAlert then
    role = "error"
  elseif passesReady > 0 or shiniesSeen > 0 then
    role = "tertiary"
  elseif online == 0 then
    role = "outline"
  end

  local container = vertical and ui.column or ui.row
  local children = {
    ui.glyph({ name = "pokeball", size = 15, color = role }),
  }

  if showCounts then
    local badgeText = `{online}/{total}`
    table.insert(children, ui.row({
      fill = `{role}/0.20`,
      radius = 7,
      paddingH = vertical and 3 or 5,
      paddingV = 1,
      align = "center",
    }, {
      ui.label({
        text = badgeText,
        fontSize = vertical and 9 or 11,
        color = role,
        fontWeight = "bold",
      }),
    }))
  end

  barWidget.render(container({ gap = vertical and 3 or 5, align = "center" }, children))

  local tooltipRows = {
    { key = "Contas", value = `{online}/{total} online` },
    { key = "Ouro/h", value = fmtCompact(status.totalGoldPerHour) },
    { key = "XP/h", value = fmtCompact(status.totalXpPerHour) },
  }
  if shiniesSeen > 0 then
    table.insert(tooltipRows, { key = "Shinies", value = `{shiniesCaught}/{shiniesSeen}` })
  end
  if passesReady > 0 then
    table.insert(tooltipRows, { key = "Passes", value = `{passesReady} pronto(s)` })
  end
  if hasAlert then
    table.insert(tooltipRows, { key = "Alerta", value = "Conta caída ou bloqueada" })
  end
  barWidget.setTooltip(tooltipRows)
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

function update()
  noctalia.setUpdateInterval(5000)
  render()
end

function onClick()
  noctalia.togglePanel(PANEL_ID)
end

function onRightClick()
  noctalia.state.set("poke.cmd", noctalia.json.encode({
    nonce = noctalia.nowMs(),
    method = "POST",
    path = "/api/window/toggle",
  }))
end
