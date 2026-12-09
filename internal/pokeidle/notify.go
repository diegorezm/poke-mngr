package pokeidle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	ColorGreen = 0x22c55e
	ColorRed   = 0xef4444
	ColorGold  = 0xf59e0b
	ColorBlue  = 0x3b82f6
)

type DiscordEmbed struct {
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Color       int                 `json:"color,omitempty"`
	Fields      []DiscordEmbedField `json:"fields,omitempty"`
	Timestamp   string              `json:"timestamp,omitempty"`
}

type DiscordEmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

// AlertEvent is a structured notification payload broadcast to Linux desktop
// notifications (Noctalia/D-Bus), optional user script hooks, and SSE /api/events.
type AlertEvent struct {
	Type      string         `json:"type"`
	Severity  string         `json:"severity"` // info | success | warning | critical
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	AccountID int            `json:"accountId,omitempty"`
	Nick      string         `json:"nick,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	Timestamp string         `json:"timestamp"`
}

type Notifier struct {
	mu            sync.RWMutex
	webhook       string
	desktopNotify bool
	hookCommand   string
	ntfyTopic     string
	ntfyServer    string
	queue         chan DiscordEmbed
	eventQueue    chan AlertEvent
	client        *http.Client

	subsMu sync.RWMutex
	subs   map[chan AlertEvent]struct{}
}

func NewNotifier(webhook string) *Notifier {
	n := &Notifier{
		webhook:    strings.TrimSpace(webhook),
		queue:      make(chan DiscordEmbed, 200),
		eventQueue: make(chan AlertEvent, 200),
		client:     &http.Client{Timeout: 15 * time.Second},
		subs:       map[chan AlertEvent]struct{}{},
	}
	return n
}

func (n *Notifier) Configure(webhook string, desktopNotify bool, hookCommand string) {
	n.mu.Lock()
	n.webhook = strings.TrimSpace(webhook)
	n.desktopNotify = desktopNotify
	n.hookCommand = strings.TrimSpace(hookCommand)
	n.mu.Unlock()
}

func (n *Notifier) ConfigureNtfy(server, topic string) {
	srv := strings.TrimRight(strings.TrimSpace(server), "/")
	if srv == "" {
		srv = "https://ntfy.sh"
	}
	n.mu.Lock()
	n.ntfyServer = srv
	n.ntfyTopic = strings.TrimLeft(strings.TrimSpace(topic), "/")
	n.mu.Unlock()
}

func (n *Notifier) SetWebhook(url string) {
	n.mu.Lock()
	n.webhook = strings.TrimSpace(url)
	n.mu.Unlock()
}

func (n *Notifier) Webhook() string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.webhook
}

func (n *Notifier) eventTargets() (desktop bool, hookCmd string, ntfyServer string, ntfyTopic string) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.desktopNotify, n.hookCommand, n.ntfyServer, n.ntfyTopic
}

// Subscribe registers a non-blocking listener for AlertEvents (used by SSE /api/events).
func (n *Notifier) Subscribe() (chan AlertEvent, func()) {
	ch := make(chan AlertEvent, 32)
	n.subsMu.Lock()
	n.subs[ch] = struct{}{}
	n.subsMu.Unlock()
	unsub := func() {
		n.subsMu.Lock()
		delete(n.subs, ch)
		n.subsMu.Unlock()
	}
	return ch, unsub
}

func (n *Notifier) dispatchEvent(ev AlertEvent) {
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	if ev.Severity == "" {
		ev.Severity = "info"
	}

	n.subsMu.RLock()
	for ch := range n.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	n.subsMu.RUnlock()

	desktop, hookCmd, _, ntfyTopic := n.eventTargets()
	if !desktop && hookCmd == "" && ntfyTopic == "" {
		return
	}
	select {
	case n.eventQueue <- ev:
	default:
	}
}

func (n *Notifier) SendEvent(ev AlertEvent) {
	n.dispatchEvent(ev)
}

func (n *Notifier) Send(embed DiscordEmbed) {
	if embed.Timestamp == "" {
		embed.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	if n.Webhook() != "" {
		select {
		case n.queue <- embed:
		default:
		}
	}
	n.dispatchEvent(alertEventFromEmbed(embed))
}

func (n *Notifier) SendSync(ctx context.Context, webhookURL string, embed DiscordEmbed) error {
	url := strings.TrimSpace(webhookURL)
	if url == "" {
		url = n.Webhook()
	}
	if url == "" {
		return fmt.Errorf("webhook do Discord não configurado")
	}
	if embed.Timestamp == "" {
		embed.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	body, err := json.Marshal(map[string]any{"embeds": []DiscordEmbed{embed}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("discord retornou HTTP %d", resp.StatusCode)
	}
	return nil
}

func (n *Notifier) TestDesktopNotification(ctx context.Context) error {
	return sendDesktopNotification(ctx, AlertEvent{
		Type:      "system.test",
		Severity:  "info",
		Title:     "PokeMngr — Notificações ativas",
		Message:   "Alertas nativos integrados ao desktop/Noctalia.",
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func (n *Notifier) TestNtfy(ctx context.Context, server, topic string) error {
	srv := strings.TrimRight(strings.TrimSpace(server), "/")
	if srv == "" {
		srv = "https://ntfy.sh"
	}
	top := strings.TrimLeft(strings.TrimSpace(topic), "/")
	if top == "" {
		return fmt.Errorf("informe um tópico ntfy")
	}
	return n.sendNtfy(ctx, srv, top, AlertEvent{
		Type:      "system.test",
		Severity:  "info",
		Title:     "PokeMngr — ntfy conectado",
		Message:   "Push no celular configurado com sucesso.",
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func (n *Notifier) sendNtfy(ctx context.Context, server, topic string, ev AlertEvent) error {
	if topic == "" {
		return nil
	}
	if server == "" {
		server = "https://ntfy.sh"
	}
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = "PokeMngr"
	}
	body := strings.TrimSpace(ev.Message)
	if body == "" {
		body = ev.Type
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/"+topic, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", title)
	switch ev.Severity {
	case "critical":
		req.Header.Set("Priority", "urgent")
		req.Header.Set("Tags", "rotating_light")
	case "warning":
		req.Header.Set("Priority", "high")
		req.Header.Set("Tags", "sparkles")
	case "success":
		req.Header.Set("Priority", "high")
		req.Header.Set("Tags", "star")
	default:
		req.Header.Set("Priority", "default")
		req.Header.Set("Tags", "bell")
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy retornou HTTP %d", resp.StatusCode)
	}
	return nil
}

func (n *Notifier) Run(ctx context.Context) {
	go n.runEventLoop(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case embed := <-n.queue:
			url := n.Webhook()
			if url == "" {
				continue
			}
			_ = n.deliverWithRetry(ctx, url, embed)
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}

func (n *Notifier) runEventLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-n.eventQueue:
			desktop, hookCmd, ntfySrv, ntfyTopic := n.eventTargets()
			if desktop {
				if err := sendDesktopNotification(ctx, ev); err != nil {
					log.Printf("[notify] falha na notificação desktop: %v", err)
				}
			}
			if hookCmd != "" {
				if err := runEventHook(ctx, hookCmd, ev); err != nil {
					log.Printf("[notify] falha no hook de evento (%s): %v", ev.Type, err)
				}
			}
			if ntfyTopic != "" {
				if err := n.sendNtfy(ctx, ntfySrv, ntfyTopic, ev); err != nil {
					log.Printf("[notify] falha no ntfy: %v", err)
				}
			}
		}
	}
}

func (n *Notifier) deliverWithRetry(ctx context.Context, url string, embed DiscordEmbed) error {
	body, _ := json.Marshal(map[string]any{"embeds": []DiscordEmbed{embed}})
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := n.client.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
			continue
		}
		return nil
	}
	return nil
}

func alertEventFromEmbed(embed DiscordEmbed) AlertEvent {
	title := strings.TrimSpace(embed.Title)
	desc := stripSimpleMarkdown(strings.TrimSpace(embed.Description))
	if len(embed.Fields) > 0 {
		parts := make([]string, 0, len(embed.Fields)+1)
		if desc != "" {
			parts = append(parts, desc)
		}
		for _, f := range embed.Fields {
			fv := stripSimpleMarkdown(strings.TrimSpace(f.Value))
			fn := strings.TrimSpace(f.Name)
			if fn != "" && fv != "" {
				parts = append(parts, fmt.Sprintf("%s: %s", fn, fv))
			} else if fv != "" {
				parts = append(parts, fv)
			}
		}
		desc = strings.Join(parts, " · ")
	}

	evType, severity := classifyEmbed(title, desc, embed.Color)
	nick := extractNickFromTitle(title)

	return AlertEvent{
		Type:      evType,
		Severity:  severity,
		Title:     title,
		Message:   desc,
		Nick:      nick,
		Timestamp: embed.Timestamp,
	}
}

func classifyEmbed(title, desc string, color int) (string, string) {
	tl := strings.ToLower(title)
	dl := strings.ToLower(desc)

	switch {
	case strings.Contains(tl, "shiny capturado"):
		return "shiny.caught", "success"
	case strings.Contains(tl, "shiny encontrado"):
		return "shiny.seen", "warning"
	case strings.Contains(tl, "drop raro"):
		return "drop.rare", "success"
	case strings.Contains(tl, "ação necessária"):
		return "account.blocked", "critical"
	case strings.Contains(dl, "caiu"):
		return "account.down", "critical"
	case strings.Contains(dl, "voltou"):
		return "account.up", "success"
	case strings.Contains(tl, "sniper"):
		return "market.sniper", "success"
	case strings.Contains(tl, "venda") || strings.Contains(tl, "acima da média") || strings.Contains(tl, "mercado"):
		return "market.sell_alert", "info"
	case strings.Contains(tl, "relatório diário"):
		return "daily.report", "info"
	}

	switch color {
	case ColorRed:
		return "alert", "critical"
	case ColorGold:
		return "alert", "warning"
	case ColorGreen:
		return "alert", "success"
	default:
		return "alert", "info"
	}
}

func extractNickFromTitle(title string) string {
	// Patterns like "✨ Shiny encontrado — Ash" or "⚠️ Ash — Ação necessária" or "Red"
	if idx := strings.Index(title, "—"); idx >= 0 {
		left := strings.TrimSpace(strings.TrimLeft(title[:idx], "⚠️✨🌟🔴🟢📊🛒 "))
		right := strings.TrimSpace(title[idx+len("—"):])
		if strings.Contains(strings.ToLower(right), "ação necessária") {
			return left
		}
		if right != "" && !strings.Contains(right, "/") {
			return right
		}
	}
	return ""
}

func stripSimpleMarkdown(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	return s
}

func sendDesktopNotification(ctx context.Context, ev AlertEvent) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return fmt.Errorf("notify-send não encontrado no PATH")
	}

	urgency := "normal"
	switch ev.Severity {
	case "critical":
		urgency = "critical"
	case "info":
		urgency = "low"
	}

	title := ev.Title
	if title == "" {
		title = "PokeMngr"
	}
	body := ev.Message
	if body == "" {
		body = ev.Type
	}

	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	args := []string{
		"--app-name=PokeMngr",
		"--urgency=" + urgency,
		"--",
		title,
		body,
	}
	cmd := exec.CommandContext(tctx, bin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runEventHook(ctx context.Context, hookCmd string, ev AlertEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(tctx, "cmd", "/C", hookCmd)
	} else {
		cmd = exec.CommandContext(tctx, "sh", "-c", hookCmd)
	}
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = append(os.Environ(),
		"POKE_EVENT="+ev.Type,
		"POKE_SEVERITY="+ev.Severity,
		"POKE_TITLE="+ev.Title,
		"POKE_MESSAGE="+ev.Message,
		"POKE_NICK="+ev.Nick,
		"POKE_TIMESTAMP="+ev.Timestamp,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
