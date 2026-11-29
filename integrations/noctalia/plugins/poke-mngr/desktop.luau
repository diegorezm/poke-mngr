--!nonstrict
-- PokeMngr desktop widget: compact Pokédex card pinned on the wallpaper.

local PANEL_ID = "diego/poke-mngr:pokedex"

local connected = noctalia.state.get("poke.connected") == true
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
  local width = tonumber(noctalia.getConfig("width")) or 340
  local online = (type(status) == "table") and (tonumber(status.online) or 0) or 0
  local total = (type(status) == "table") and (tonumber(status.total) or 0) or 0
  local hasAlert = (type(status) == "table") and (status.hasAlert == true)
  local passesReady = (type(status) == "table") and (tonumber(status.passesReady) or 0) or 0

  local lensColor = connected and (hasAlert and "#fbbf24" or "#38bdf8") or "#64748b"

  local rows = {
    ui.row({
      fill = "primary",
      radius = 10,
      paddingH = 10,
      paddingV = 8,
      gap = 8,
      align = "center",
      onClick = function()
        noctalia.togglePanel(PANEL_ID)
      end,
    }, {
      ui.box({ width = 18, height = 18, radius = 9, fill = lensColor, border = "on_primary", borderWidth = 2 }),
      ui.label({ text = "POKÉDEX", fontSize = 12, fontWeight = "bold", color = "on_primary", flexGrow = 1 }),
      ui.label({
        text = connected and `{online}/{total} ON` or "OFFLINE",
        fontSize = 11,
        fontWeight = "bold",
        color = "on_primary/0.9",
      }),
    }),
  }

  if not connected or type(status) ~= "table" then
    table.insert(rows, ui.label({
      text = "PokeMngr não detectado",
      fontSize = 11,
      color = "on_surface_variant",
    }))
  else
    table.insert(rows, ui.row({ gap = 8, justify = "space_between" }, {
      ui.label({ text = `Ouro/h {fmtCompact(status.totalGoldPerHour)}`, fontSize = 11, fontWeight = "bold", color = "tertiary" }),
      ui.label({ text = `XP/h {fmtCompact(status.totalXpPerHour)}`, fontSize = 11, fontWeight = "bold", color = "secondary" }),
      ui.label({ text = `★ {status.sessionShiniesCaught or 0}/{status.sessionShiniesSeen or 0}`, fontSize = 11, fontWeight = "bold", color = "on_surface" }),
    }))

    local accounts = type(status.accounts) == "table" and status.accounts or {}
    for _, acc in ipairs(accounts) do
      local dot = (acc.state == "ONLINE") and "#22c55e" or ((acc.state == "BLOCKED") and "error" or "#f59e0b")
      local rightText = (acc.state == "ONLINE")
        and `{acc.huntName or acc.huntSlug or "-"} · {fmtCompact(acc.goldPerHour)}g/h`
        or (acc.state or "OFF")

      table.insert(rows, ui.row({
        key = `dw-{acc.id}`,
        fill = "surface_container_low/0.85",
        radius = 8,
        paddingH = 8,
        paddingV = 5,
        gap = 6,
        align = "center",
      }, {
        ui.box({ width = 7, height = 7, radius = 4, fill = dot }),
        ui.label({ text = acc.nick or "Conta", fontSize = 11, fontWeight = "semibold", color = "on_surface", flexGrow = 1 }),
        ui.label({ text = rightText, fontSize = 10, color = "on_surface_variant", maxLines = 1 }),
      }))
    end

    if passesReady > 0 then
      table.insert(rows, ui.label({
        text = `{passesReady} passe(s) pronto(s) para resgate`,
        fontSize = 10,
        fontWeight = "bold",
        color = "primary",
      }))
    end
  end

  desktopWidget.render(ui.column({
    width = width,
    fill = "surface_container/0.88",
    radius = 14,
    padding = 10,
    gap = 6,
    border = "outline_variant/0.6",
    borderWidth = 1,
  }, rows))
end

status = decodeStatus(noctalia.state.get("poke.status_json"))

noctalia.state.watch("poke.connected", function(v)
  connected = v == true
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

render()
