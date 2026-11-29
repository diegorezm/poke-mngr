--!nonstrict
-- PokeMngr launcher provider: type `/pk` in Noctalia launcher for quick status & actions.

local PANEL_ID = "diego/poke-mngr:pokedex"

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

local function sendCmd(path, toast)
  noctalia.state.set("poke.cmd", noctalia.json.encode({
    nonce = noctalia.nowMs(),
    method = "POST",
    path = path,
    toast = toast,
  }))
end

function onQuery(query)
  local q = string.lower(query or "")
  local connected = noctalia.state.get("poke.connected") == true
  local status = decodeStatus(noctalia.state.get("poke.status_json"))
  local results = {}

  local function add(item)
    if #q == 0 or string.find(string.lower(item.title), q, 1, true) or string.find(string.lower(item.subtitle or ""), q, 1, true) then
      table.insert(results, item)
    end
  end

  add({
    id = "open_pokedex",
    title = "Abrir Card Pokédex",
    subtitle = connected and type(status) == "table"
      and `{status.online or 0}/{status.total or 0} contas online`
      or "PokeMngr offline",
    glyph = "pokeball",
  })

  if connected then
    add({
      id = "toggle_window",
      title = "Mostrar / Ocultar PokeMngr",
      subtitle = "Alternar janela principal do app",
      glyph = "app-window",
    })
    add({
      id = "claim_all",
      title = "Resgatar Todos os Passes",
      subtitle = (type(status) == "table" and (tonumber(status.passesReady) or 0) > 0)
        and `{status.passesReady} passe(s) pronto(s)`
        or "Verificar e resgatar passes disponíveis",
      glyph = "gift",
    })
    add({
      id = "deck_open",
      title = "Abrir Telas do Deck",
      subtitle = "Abrir janelas visuais das contas",
      glyph = "device-gamepad-2",
    })
    add({
      id = "deck_close",
      title = "Fechar Telas do Deck",
      subtitle = "Fechar janelas visuais para economizar RAM",
      glyph = "eye-off",
    })

    if type(status) == "table" and type(status.accounts) == "table" then
      for _, acc in ipairs(status.accounts) do
        add({
          id = `restart:{acc.id}:{acc.nick or ""}`,
          title = `Reconectar {acc.nick or "Conta"}`,
          subtitle = `Estado atual: {acc.state or "OFF"} · {acc.huntName or acc.huntSlug or "sem hunt"}`,
          glyph = "refresh",
        })
      end
    end
  end

  launcher.setResults(query, results)
end

function onActivate(id)
  if id == "open_pokedex" then
    noctalia.togglePanel(PANEL_ID)
  elseif id == "toggle_window" then
    sendCmd("/api/window/toggle", nil)
  elseif id == "claim_all" then
    sendCmd("/api/pass/claim-all", "Resgatando todos os passes...")
  elseif id == "deck_open" then
    sendCmd("/api/deck/open", "Abrindo telas do Deck...")
  elseif id == "deck_close" then
    sendCmd("/api/deck/close", "Telas do Deck fechadas")
  elseif string.sub(id, 1, 8) == "restart:" then
    local accId, nick = string.match(id, "^restart:(%d+):(.*)$")
    if accId then
      sendCmd(`/api/accounts/{accId}/restart`, `Reconectando {nick}...`)
    end
  end
end
