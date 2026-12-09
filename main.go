package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"poke-mngr/internal/applog"
	"poke-mngr/internal/config"
	"poke-mngr/internal/pokeidle"
	"poke-mngr/internal/server"
	"poke-mngr/internal/service"
	"poke-mngr/internal/store"
	"poke-mngr/internal/updater"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var trayIcon []byte

func init() {
	application.RegisterEvent[pokeidle.TelemetrySnapshot]("telemetry")
	application.RegisterEvent[pokeidle.ChatEvent]("chat")
	application.RegisterEvent[service.ExternalTheme]("theme:external")
}

type desktopActionsAdapter struct {
	showMain func()
	hideMain func()
	toggle   func()
	appSvc   *service.AppService
}

func (a desktopActionsAdapter) ShowWindow()                      { a.showMain() }
func (a desktopActionsAdapter) HideWindow()                      { a.hideMain() }
func (a desktopActionsAdapter) ToggleWindow()                    { a.toggle() }
func (a desktopActionsAdapter) OpenAllDeck() error               { return a.appSvc.OpenAllGameWindows() }
func (a desktopActionsAdapter) CloseAllDeck()                    { a.appSvc.CloseAllGameWindows() }
func (a desktopActionsAdapter) ReloadExternalTheme() (bool, error) { return a.appSvc.ReloadExternalTheme() }

type localAPIController struct {
	mu      sync.Mutex
	mgr     *pokeidle.AccountManager
	desktop server.DesktopActions
	srv     *server.Server
	addr    string
	token   string
}

func (c *localAPIController) Apply(gs config.GlobalSettings) {
	enabled := gs.LocalAPIEnabled
	addr := strings.TrimSpace(gs.LocalAPIAddr)
	token := strings.TrimSpace(gs.LocalAPIToken)
	if envAddr := strings.TrimSpace(os.Getenv("POKE_MNGR_LOCAL_API_ADDR")); envAddr != "" {
		enabled = true
		addr = envAddr
	}
	if envTok := strings.TrimSpace(os.Getenv("POKE_MNGR_LOCAL_API_TOKEN")); envTok != "" {
		token = envTok
	}
	if addr == "" {
		addr = config.DefaultLocalAPIAddr
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !enabled {
		c.stopLocked()
		return
	}
	if !server.IsLoopbackAddr(addr) {
		log.Printf("[local-api] ignorando endereço não-loopback %q (use 127.0.0.1:<porta>)", addr)
		c.stopLocked()
		return
	}
	if c.srv != nil && c.addr == addr && c.token == token {
		return
	}
	c.stopLocked()

	srv := server.New(
		addr,
		token,
		c.mgr,
		nil,
		server.WithDesktopActions(c.desktop),
		server.WithLocalOnly(true),
	)
	c.srv = srv
	c.addr = addr
	c.token = token
	go func() {
		if err := srv.Start(); err != nil {
			log.Printf("[local-api] erro ao escutar em %s: %v", addr, err)
		}
	}()
}

func (c *localAPIController) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
}

func (c *localAPIController) stopLocked() {
	if c.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.srv.Shutdown(ctx)
	c.srv = nil
	c.addr = ""
	c.token = ""
}

func main() {
	closeLog, logErr := applog.Init(config.LogPath())
	defer closeLog()
	if logErr != nil {
		log.Printf("[applog] falha ao abrir arquivo de log: %v", logErr)
	}
	log.Printf("[boot] PokeMngr v%s (%s/%s) log=%s", updater.Version, runtime.GOOS, runtime.GOARCH, config.LogPath())
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[panic] %v\n%s", r, string(debug.Stack()))
			panic(r)
		}
	}()

	st, err := store.Open(config.DBPath())
	if err != nil {
		log.Fatalf("falha ao abrir banco de dados: %v", err)
	}
	defer st.Close()

	mgr := pokeidle.NewAccountManager(st)
	appSvc := service.NewAppService(mgr)

	var quitting atomic.Bool
	var hiddenByUser atomic.Bool
	var mainWin *application.WebviewWindow
	var tray *application.SystemTray
	isDev := os.Getenv("FRONTEND_DEVSERVER_URL") != ""

	showMain := func() {
		if mainWin == nil {
			return
		}
		hiddenByUser.Store(false)
		mainWin.Show()
		if mainWin.IsMinimised() {
			mainWin.UnMinimise()
		}
		mainWin.Focus()
	}

	hideMain := func() {
		if mainWin == nil {
			return
		}
		hiddenByUser.Store(true)
		mainWin.Hide()
	}

	toggleMain := func() {
		if mainWin == nil {
			return
		}
		if mainWin.IsVisible() {
			hideMain()
		} else {
			showMain()
		}
	}

	localAPI := &localAPIController{
		mgr: mgr,
		desktop: desktopActionsAdapter{
			showMain: showMain,
			hideMain: hideMain,
			toggle:   toggleMain,
			appSvc:   appSvc,
		},
	}

	var singleInstance *application.SingleInstanceOptions
	if !isDev {
		singleInstance = &application.SingleInstanceOptions{
			UniqueID: "com.pokemngr.desktop.v1",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				showMain()
			},
		}
	}

	app := application.New(application.Options{
		Name:        "PokeMngr",
		Description: "Gerenciador Desktop multi-conta para PokéIdle",
		Icon:        trayIcon,
		Services: []application.Service{
			application.NewService(appSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		SingleInstance: singleInstance,
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
			ProgramName:                   "poke-mngr",
		},
		OnShutdown: func() {
			quitting.Store(true)
			localAPI.Stop()
			appSvc.CloseAllGameWindows()
			mgr.Stop()
		},
	})
	appSvc.BindApp(app)

	gs := mgr.Settings()
	startHidden := gs.StartMinimized
	mainWin = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "PokeMngr — PokéIdle Desktop",
		Width:            1280,
		Height:           820,
		MinWidth:         900,
		MinHeight:        600,
		Hidden:           startHidden,
		BackgroundColour: application.NewRGB(9, 11, 20),
		URL:              "/",
	})

	// By default (MinimizeToTrayOnClose=true), clicking X hides to the system tray so accounts
	// keep farming in the background. When disabled in Settings, clicking X quits cleanly and
	// stops all background processes (WebSockets, bridge, game/live windows).
	mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		if mgr.Settings().MinimizeToTrayOnClose {
			e.Cancel()
			hideMain()
			return
		}
		e.Cancel()
		quitting.Store(true)
		go app.Quit()
	})

	// Safety net: if WebView2 delays NavigationCompleted on Windows, force-show the main window
	// so the app never gets stuck showing only the tray icon.
	if !startHidden {
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
			go func() {
				time.Sleep(2 * time.Second)
				if mainWin != nil && !mainWin.IsVisible() && !quitting.Load() && !hiddenByUser.Load() {
					showMain()
				}
			}()
		})
	}

	// System Tray setup
	tray = app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("PokeMngr — Iniciando...")

	trayMenu := app.NewMenu()
	trayMenu.Add("Abrir Painel").OnClick(func(_ *application.Context) {
		showMain()
	})
	trayMenu.Add("Abrir Telas do Jogo (Deck)").OnClick(func(_ *application.Context) {
		_ = appSvc.OpenAllGameWindows()
	})
	trayMenu.Add("Fechar Telas do Jogo (Economizar RAM)").OnClick(func(_ *application.Context) {
		appSvc.CloseAllGameWindows()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Minimizar para Bandeja").OnClick(func(_ *application.Context) {
		hideMain()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Sair do PokeMngr").OnClick(func(_ *application.Context) {
		quitting.Store(true)
		app.Quit()
	})
	tray.SetMenu(trayMenu)
	tray.OnClick(func() {
		if mainWin == nil {
			return
		}
		if mainWin.IsVisible() {
			hideMain()
		} else {
			showMain()
		}
	})
	tray.OnDoubleClick(func() {
		showMain()
	})

	// Wire telemetry events + tray tooltip updates
	mgr.SetTelemetryHandler(func(snap pokeidle.TelemetrySnapshot) {
		app.Event.Emit("telemetry", snap)
		online := 0
		for _, a := range snap.Accounts {
			if a.State == pokeidle.StateOnline {
				online++
			}
		}
		if tray != nil {
			tray.SetTooltip(fmt.Sprintf("PokeMngr — %d/%d contas online", online, len(snap.Accounts)))
		}
	})
	mgr.Chat().SetEventHandler(func(ev pokeidle.ChatEvent) {
		app.Event.Emit("chat", ev)
	})
	mgr.SetSettingsChangeHandler(func(next config.GlobalSettings) {
		localAPI.Apply(next)
	})

	if err := mgr.Start(context.Background()); err != nil {
		log.Fatalf("falha ao iniciar motor PokéIdle: %v", err)
	}
	localAPI.Apply(mgr.Settings())

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
