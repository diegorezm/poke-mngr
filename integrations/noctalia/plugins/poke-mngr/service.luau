--!nonstrict
-- PokeMngr headless service: polls GET /api/status and executes commands
-- requested by bar.luau, panel.luau, desktop.luau, and launcher.luau.

local apiUrl = "http://127.0.0.1:47890"
local apiToken = ""
local pollMs = 3000
local inFlight = false

local function reloadConfig()
  local rawUrl = noctalia.getConfig("api_url")
  if type(rawUrl) == "string" and #rawUrl > 0 then
    apiUrl = rawUrl:gsub("/+$", "")
  else
    apiUrl = "http://127.0.0.1:47890"
  end

  local rawToken = noctalia.getConfig("api_token")
  apiToken = type(rawToken) == "string" and rawToken or ""

  local rawInterval = tonumber(noctalia.getConfig("poll_interval_ms")) or 3000
  if rawInterval < 1000 then
    rawInterval = 1000
  elseif rawInterval > 30000 then
    rawInterval = 30000
  end
  pollMs = rawInterval
  noctalia.setUpdateInterval(pollMs)
end

local function buildHeaders(hasBody)
  local headers = {}
  if #apiToken > 0 then
    table.insert(headers, `Authorization: Bearer {apiToken}`)
  end
  if hasBody then
    table.insert(headers, "Content-Type: application/json")
  end
  return headers
end

local function fetchStatus()
  if inFlight then
    return
  end
  inFlight = true
  noctalia.http({
    url = `{apiUrl}/api/status`,
    method = "GET",
    headers = buildHeaders(false),
  }, function(res)
    inFlight = false
    if res.ok and res.status >= 200 and res.status < 300 and type(res.body) == "string" and #res.body > 0 then
      noctalia.state.set("poke.connected", true)
      noctalia.state.set("poke.error", "")
      noctalia.state.set("poke.status_json", res.body)
      noctalia.state.set("poke.updated_ms", noctalia.nowMs())
    else
      noctalia.state.set("poke.connected", false)
      if not res.ok then
        noctalia.state.set("poke.error", "PokeMngr offline")
      elseif res.status == 401 then
        noctalia.state.set("poke.error", "Token da API inválido (401)")
      else
        noctalia.state.set("poke.error", `HTTP {res.status}`)
      end
    end
  end)
end

local function runCommand(raw)
  if type(raw) ~= "string" or #raw == 0 then
    return
  end
  local ok, cmd = pcall(noctalia.json.decode, raw)
  if not ok or type(cmd) ~= "table" then
    return
  end
  if cmd.refresh then
    fetchStatus()
    return
  end
  if type(cmd.path) ~= "string" or #cmd.path == 0 then
    return
  end
  local method = type(cmd.method) == "string" and cmd.method or "POST"
  local body = nil
  if cmd.body ~= nil then
    local encOk, encoded = pcall(noctalia.json.encode, cmd.body)
    if encOk then
      body = encoded
    end
  end

  noctalia.http({
    url = `{apiUrl}{cmd.path}`,
    method = method,
    headers = buildHeaders(body ~= nil),
    body = body,
  }, function(res)
    if res.ok and res.status >= 200 and res.status < 300 then
      if type(cmd.toast) == "string" and #cmd.toast > 0 then
        noctalia.notify("PokeMngr", cmd.toast)
      end
      fetchStatus()
    else
      noctalia.notifyError("PokeMngr", `Falha na ação ({res.status})`)
    end
  end)
end

noctalia.state.set("poke.connected", false)
noctalia.state.set("poke.error", "Conectando...")
noctalia.state.set("poke.status_json", "")

noctalia.state.watch("poke.cmd", function(value)
  runCommand(value)
end)

reloadConfig()
fetchStatus()

function update()
  fetchStatus()
end

function onConfigChanged()
  reloadConfig()
  fetchStatus()
end

function onIpc(event, payload)
  if event == "refresh" then
    fetchStatus()
  elseif event == "toggle-window" then
    runCommand(noctalia.json.encode({ method = "POST", path = "/api/window/toggle" }))
  elseif event == "claim-passes" then
    runCommand(noctalia.json.encode({
      method = "POST",
      path = "/api/pass/claim-all",
      toast = "Passes resgatados!",
    }))
  elseif event == "action" and type(payload) == "string" then
    runCommand(payload)
  end
end
