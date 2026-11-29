# Plano — Integração Linux, Noctalia v5 e Scripts

Plano técnico para integrar o **PokeMngr** ao desktop Linux (Niri + Noctalia v5.6+), scripts de automação e theming dinâmico, mantendo compatibilidade total com Windows e sem duplicar processos disputando o SQLite.

---

## Objetivos & Escopo

1. **API Local no App Desktop + CLI/Scripts:** expor telemetria e ações rápidas direto do processo desktop já em execução (`127.0.0.1`), destravando scripts, keybinds do Niri e o plugin do Noctalia.
2. **Plugin Nativo Noctalia v5 (Luau) — Card Pokédex:** widget compacto na barra + card flutuante estilo Pokédex (e variante opcional de desktop widget) exibindo contas, farm e ações rápidas.
3. **Notificações Nativas Linux + Hooks de Script:** enviar alertas importantes (shiny, queda/bloqueio, sniper, passe) direto pro histórico do Noctalia e permitir disparar scripts locais por evento.
4. **Tema Sincronizado com o Noctalia:** integrar o PokeMngr ao pipeline `user-templates.toml` do Noctalia com hot-reload automático, preservando os temas **Pokédex Red** (Light) e **Smoked Carbon** (Dark).

> **Fora de escopo inicial:** modo daemon `systemd --user` separado (`cmd/server`) pode ser adicionado depois caso haja necessidade de rodar 100% headless sem GUI.

---

## Arquitetura Geral

```text
                  ┌──────────────────────────────────────┐
                  │       PokeMngr Desktop (Wails)       │
                  │  main.go + AccountManager + SQLite   │
                  └──────┬───────────────┬──────────┬────┘
                         │               │          │
        API HTTP/WS      │   Event Bus   │          │  Watch/Reload
       (127.0.0.1)       │ (Async Queue) │          │  theme-noctalia.json
                         ▼               ▼          ▲
        ┌─────────────────────┐   ┌──────────────┐  │  ┌────────────────────┐
        │ • Plugin Noctalia   │   │ • Discord    │  └──┤ Noctalia Templates │
        │   (Luau: bar +      │   │ • notify-send│     │ user-templates.toml│
        │    card Pokédex)    │   │   / D-Bus    │     └────────────────────┘
        │ • poke-mngr-ctl     │   │ • Script Hook│
        │ • Scripts / Niri    │   └──────────────┘
        └─────────────────────┘
```

---

## Pilar 1 — API Local no App Desktop + CLI/Scripts

### Contexto Atual
- [internal/server/server.go](../internal/server/server.go) já expõe `/healthz`, `/api/telemetry`, `/ws/telemetry`, `/api/accounts` e `/api/settings`, mas hoje só é inicializado em [cmd/server/main.go](../cmd/server/main.go).
- O app desktop ([main.go](../main.go)) gerencia `AccountManager`, `AppService` e o SQLite em `~/.config/PokeMngr/app.db`. Subir a API dentro do próprio app desktop evita conflito de locks no SQLite e conexões WS duplicadas.

### Mudanças Planejadas
1. **Listener local opcional no `main.go`:**
   - Adicionar configurações em `GlobalSettings` ([internal/config/config.go](../internal/config/config.go)):
     - `LocalAPIEnabled bool` (default `false` no Windows, ou opt-in/env `POKE_MNGR_LOCAL_API_ADDR`, porta sugerida `127.0.0.1:47890`).
     - `LocalAPIAddr string` (sempre restrito a loopback `127.0.0.1` / `localhost` no modo desktop).
     - `LocalAPIToken string` (opcional, via `Authorization: Bearer ...` se definido).
   - Encerramento gracioso no `OnShutdown` do Wails (`srv.Shutdown` com timeout curto).
   - Proteção contra CSRF de abas web locais: rejeitar requisições mutáveis (`POST`/`PUT`/`DELETE`) que contenham header `Origin` não-vazio (ou exigir header customizado `X-PokeMngr-Client`).

2. **Novos endpoints em `internal/server/server.go`:**
   - **Leitura:**
     - `GET /api/status` — resumo compacto para barra/scripts (`online`, `total`, `hasAlert`, `passesReady`, `sessionShinies`, `totalGoldPerHour`, `totalXpPerHour`, lista resumida das contas).
     - `GET /api/telemetry` — snapshot completo (já existe).
     - `WS /ws/telemetry` — stream 1Hz (já existe).
     - `GET /api/events` (SSE) — stream leve de eventos (shiny, queda, bloqueio, sniper, passe) para scripts e integrações reativas sem polling.
   - **Ações (delegando para `AccountManager` / `AppService`):**
     - `POST /api/accounts/{id}/restart` — reinicia conexão da conta.
     - `POST /api/accounts/{id}/hunt` (`{"slug": "..."}`) e `DELETE /api/accounts/{id}/hunt/pending`.
     - `POST /api/accounts/{id}/claim-pass` e `POST /api/pass/claim-all`.
     - `POST /api/accounts/{id}/sell-depot`.
     - `POST /api/window/show` / `POST /api/window/hide` / `POST /api/window/toggle` — controla a janela principal do PokeMngr (útil para keybinds do Niri e clique no card do Noctalia).
     - `POST /api/deck/open` / `POST /api/deck/close` — abre/fecha telas do jogo.
     - `POST /api/theme/reload` — força recarga do tema externo (usado pelo `post_hook` do Noctalia).

3. **CLI / Wrapper de Scripts (`integrations/linux/poke-mngr-ctl`):**
   - Script shell mínimo (dependendo apenas de `curl` e `jq`, já disponíveis no sistema) para uso direto em terminal, keybinds do Niri e `noctalia dmenu`:
     - `poke-mngr-ctl status [--json]`
     - `poke-mngr-ctl accounts`
     - `poke-mngr-ctl restart <id>`
     - `poke-mngr-ctl hunt <id> <slug>`
     - `poke-mngr-ctl claim-pass [id|all]`
     - `poke-mngr-ctl window [show|hide|toggle]`
     - `poke-mngr-ctl deck [open|close]`

---

## Pilar 2 — Plugin Nativo Noctalia v5 (Luau): Card Pokédex

### Conceito Visual
Um **cardzinho compacto inspirado numa Pokédex**, acessível direto da barra do Noctalia (ou por atalho do Niri via `noctalia msg panel-toggle`) e opcionalmente fixável no desktop:
- **Cabeçalho estilo Pokédex:** "lente/LED" principal refletindo saúde geral (azul/verde tudo online, âmbar cooldown/passe pronto, vermelho conta caída/bloqueada), mini indicadores por conta (até 4 slots) e botão rápido para abrir o app completo.
- **Visor das contas:** lista limpa com cada conta (nick, estado, Pokémon ativo + nível, mapa/hunt atual, `Gold/h`, `XP/h`, estoque da pokébola/poção equipada e contagem de shinies da sessão).
- **Rodapé de ações rápidas:** botões diretos para **Resgatar Passes** (quando `passesReady > 0`), **Reconectar caídas**, **Deck (abrir/fechar)** e **Abrir Painel**.

### Estrutura do Plugin (`integrations/noctalia/poke-mngr/`)
Compatível com a API Luau do Noctalia v5.6+:
- `plugin.toml` — manifesto declarando:
  - `[[setting]]`: `api_url` (default `http://127.0.0.1:47890`), `api_token`, `poll_interval_ms` (default `3000`), `show_gold_rate`.
  - `[[service]]` (`service.luau`): polling leve via `noctalia.http` + `noctalia.json.decode`, publicando o snapshot resumido via `noctalia.state.set(...)` e tratando graciosamente quando o PokeMngr estiver fechado (`offline`).
  - `[[widget]]` (`widget.luau`): pílula na barra (ícone + `3/4`, alerta visual em queda/bloqueio ou badge de shiny/passe); clique dispara `panel-toggle` do card Pokédex.
  - `[[panel]]` (`panel.luau`): o **card Pokédex flutuante** montado com a árvore declarativa `ui.*` (`panel.render`), observando `noctalia.state.watch` e acionando endpoints `POST` da API local nos cliques dos botões.
  - `[[desktop_widget]]` (`desktop_widget.luau`, opcional): versão compacta do mesmo card Pokédex fixa no wallpaper, reutilizando o estado do `service.luau`.
  - `[[launcher_provider]]` (`launcher.luau`, opcional): prefixo `/pk` no launcher do Noctalia para ações rápidas (ver status, abrir app, resgatar passes, reconectar).

### Instalação & Dotfiles Hygiene
- Código-fonte versionado dentro do repositório em `integrations/noctalia/poke-mngr/`.
- Linkagem/instalação no Noctalia feita sob demanda (sem poluir `~/.config` automaticamente).

---

## Pilar 3 — Notificações Nativas no Noctalia + Hooks de Script

### Contexto Atual
Hoje [internal/pokeidle/notify.go](../internal/pokeidle/notify.go) só entrega embeds para webhook do Discord (`Notifier.Send(DiscordEmbed)`).

### Mudanças Planejadas
1. **Desacoplar eventos de alerta (`AlertEvent`):**
   - Introduzir um tipo estruturado no pacote `pokeidle` (sem quebrar o formato existente do Discord):
     ```go
     type AlertEvent struct {
         Type      string         `json:"type"`      // shiny.seen, shiny.caught, account.down, account.up, account.blocked, market.sniper, market.sell_alert, pass.ready, daily.report
         Severity  string         `json:"severity"`  // info | success | warning | critical
         Title     string         `json:"title"`
         Message   string         `json:"message"`
         AccountID int            `json:"accountId,omitempty"`
         Nick      string         `json:"nick,omitempty"`
         Data      map[string]any `json:"data,omitempty"`
         Timestamp string         `json:"timestamp"`
     }
     ```
   - Um dispatcher assíncrono recebe `AlertEvent` (fila com buffer, **nunca** chamado sob `ac.mu.Lock()`) e distribui para:
     1. **Discord Webhook** (mantém comportamento atual).
     2. **Notificação Desktop Linux** (cai automaticamente nos popups e no `NotificationHistory` do Noctalia):
        - Envio via `notify-send` (ou D-Bus `org.freedesktop.Notifications`) em goroutine separada, com `--app-name=PokeMngr`, urgência mapeada por severidade (`low`/`normal`/`critical`) e ícone do app.
        - Toggle em `GlobalSettings`: `DesktopNotifyEnabled bool` + filtro de categorias se necessário.
     3. **Script Hook** (opt-in):
        - Campo `EventHookCommand string` em `GlobalSettings` (vazio = desativado).
        - Executa o comando/script configurado com timeout (ex.: 10s), passando o `AlertEvent` em JSON no `stdin` e variáveis básicas no ambiente (`POKE_EVENT`, `POKE_SEVERITY`, `POKE_NICK`, `POKE_TITLE`).
     4. **SSE `/api/events`** (Pilar 1): publica o mesmo `AlertEvent` para clientes conectados na API local.

---

## Pilar 4 — Tema Sincronizado com o Noctalia

### Contexto Atual
- O design system do frontend usa CSS variables centralizadas em [frontend/src/index.css](../frontend/src/index.css) (`:root` para **Pokédex Red** e `[data-theme="night"]` para **Smoked Carbon**) alternadas em [frontend/src/App.tsx](../frontend/src/App.tsx).
- O Noctalia já aplica templates via `~/.config/noctalia/user-templates.toml` (mesmo padrão usado para `t3-code`, `nvim`, `rofi` e `tmux`).

### Fluxo de Integração
1. **Template do Noctalia (`integrations/noctalia/templates/poke-mngr.json`):**
   - Mapeia os tokens Material/Noctalia (`surface`, `surface_container_*`, `primary`, `on_surface`, `on_surface_variant`, `outline`, `error`, `tertiary`, etc.) para as CSS variables do PokeMngr (`--bg-canvas`, `--shell-bg`, `--shell-rail`, `--panel-bg`, `--panel-alt`, `--panel-deep`, `--stage-bg`, `--ink`, `--ink-muted`, `--ink-subtle`, `--border-*`, `--dex-red`, `--row-active-*`, etc.), incluindo `appearance` (`dark` | `light`).
   - Entrada sugerida em `~/.config/noctalia/user-templates.toml`:
     ```toml
     [theme.templates.user.poke-mngr]
     input_path  = "$XDG_CONFIG_HOME/noctalia/templates/poke-mngr.json"
     output_path = "~/.config/PokeMngr/theme-noctalia.json"
     post_hook   = "curl -sf -X POST http://127.0.0.1:47890/api/theme/reload || true"
     ```

2. **Leitura e Hot-Reload no PokeMngr:**
   - **Backend:**
     - Ler `~/.config/PokeMngr/theme-noctalia.json` (via `config.DataDir()`) em `AppService.GetExternalTheme()`.
     - Ao receber `POST /api/theme/reload` (ou detectar mudança no arquivo), reler o JSON e emitir o evento Wails `"theme:external"` com a nova paleta.
   - **Frontend (`App.tsx` + `index.css`):**
     - Estender `DsTheme` para `"day" | "night" | "noctalia"` (a opção `"noctalia"` aparece/fica disponível quando `theme-noctalia.json` existe, com fallback automático para `night`/`day` caso ausente).
     - Quando `theme === "noctalia"`, aplicar `data-theme="noctalia"` (e `data-appearance="dark"|"light"`) e injetar as CSS variables dinâmicas no `document.documentElement.style`.
     - Respeitar integralmente as diretrizes do React Compiler (0 bailouts) e manter contraste adequado tanto em paletas claras quanto escuras do Noctalia.

---

## Fases de Implementação

| Fase | Status | Entregáveis |
|---|---|---|
| **Fase 1 — API Local + CLI** | ✅ | Listener loopback em `main.go`, `/api/status`, rotas de ação, proteção CSRF local e `integrations/linux/poke-mngr-ctl`. |
| **Fase 2 — Alertas Nativos + Hooks** | ✅ | `AlertEvent` dispatcher em `notify.go`, notificações Linux (`notify-send`), script hook configurável e SSE `/api/events`. |
| **Fase 3 — Tema Noctalia** | ✅ | `integrations/noctalia/templates/poke-mngr.json`, `GetExternalTheme` + `/api/theme/reload` + watcher 3s + modo `noctalia` no frontend. |
| **Fase 4 — Plugin Noctalia (Card Pokédex)** | ✅ | `integrations/noctalia/plugins/poke-mngr/` (`service`, `bar`, `panel` Pokédex, `desktop` widget e `/pk` launcher). |

---

## Como Ativar no Linux / Noctalia

### 1. Plugin Pokédex no Noctalia v5
Registre a pasta local do repositório como fonte de plugins (sem copiar arquivos para `~/.config`):

```bash
noctalia msg plugins source add poke-mngr path /home/diego/code/projects/poke-mngr/integrations/noctalia/plugins
noctalia msg plugins enable diego/poke-mngr
```

Depois adicione o widget **PokeMngr Pokédex** na barra (ou o desktop widget) pelas configurações do Noctalia, ou abra o card direto por keybind no Niri:

```bash
noctalia msg panel-toggle diego/poke-mngr:pokedex
```

### 2. Tema Sincronizado com o Noctalia
Copie ou linke `integrations/noctalia/templates/poke-mngr.json` em `~/.config/noctalia/templates/poke-mngr.json` e adicione em `~/.config/noctalia/user-templates.toml`:

```toml
[theme.templates.user.poke-mngr]
input_path  = "$XDG_CONFIG_HOME/noctalia/templates/poke-mngr.json"
output_path = "~/.config/PokeMngr/theme-noctalia.json"
post_hook   = "curl -sf -X POST http://127.0.0.1:47890/api/theme/reload || true"
```

Em seguida aplique com `noctalia msg templates-apply` — o botão de tema no topo do PokeMngr passará a incluir o modo **Noctalia** (com hot-reload automático ao trocar wallpaper/paleta).

### 3. CLI / Scripts / Keybinds do Niri
Linke `integrations/linux/poke-mngr-ctl` em `~/.local/bin/poke-mngr-ctl` (ou execute direto):

```bash
poke-mngr-ctl status
poke-mngr-ctl accounts
poke-mngr-ctl claim-pass all
poke-mngr-ctl menu          # menu rápido via noctalia dmenu
poke-mngr-ctl events        # stream SSE em tempo real
```
