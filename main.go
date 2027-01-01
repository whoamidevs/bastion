// Command Bastion Terminal is the desktop application (Wails). The CLI/TUI lives in cmd/bastion.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"bastion/internal/config"
	"bastion/internal/desktop"
)

//go:embed all:frontend/dist
var assets embed.FS

// Version is set by the linker in releases.
var Version = "0.3.1-dev"

func main() {
	app, err := desktop.New(Version)
	if err != nil {
		fatal(err)
	}
	opts := &options.App{
		Title:     "Bastion Terminal",
		Width:     1380,
		Height:    860,
		MinWidth:  960,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 14, G: 16, B: 22, A: 1},
		// Files tab: dropping files from Finder uploads them. Wails hands over
		// real paths; the webview's own drop (which would open the file) is off.
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		OnStartup:   app.Startup,
		OnShutdown:  app.Shutdown,
		Bind:        []interface{}{app},
		Windows: &windows.Options{
			// The title bar follows the app's theme (the frontend switches it
			// with WindowSetLightTheme/DarkTheme); dark matches the default.
			Theme:                windows.Dark,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			// The title bar continues the app's own header (Windows 11).
			CustomTheme: &windows.ThemeSettings{
				DarkModeTitleBar:           windows.RGB(18, 21, 29),
				DarkModeTitleBarInactive:   windows.RGB(18, 21, 29),
				DarkModeTitleText:          windows.RGB(230, 233, 239),
				DarkModeTitleTextInactive:  windows.RGB(123, 131, 152),
				DarkModeBorder:             windows.RGB(37, 43, 57),
				DarkModeBorderInactive:     windows.RGB(37, 43, 57),
				LightModeTitleBar:          windows.RGB(255, 255, 255),
				LightModeTitleBarInactive:  windows.RGB(255, 255, 255),
				LightModeTitleText:         windows.RGB(23, 27, 38),
				LightModeTitleTextInactive: windows.RGB(107, 115, 135),
				LightModeBorder:            windows.RGB(225, 228, 236),
				LightModeBorderInactive:    windows.RGB(225, 228, 236),
			},
			WebviewUserDataPath: webviewData(),
			DisablePinchZoom:    true,
			// The installer looks for this class to see whether Bastion runs.
			WindowClassName: "BastionTerminalWindow",
			Messages:        windowsMessages(),
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			About: &mac.AboutInfo{
				Title:   "Bastion Terminal",
				Message: "SSH через Tor/прокси и харденинг серверов без потери доступа.\n" + Version,
			},
		},
	}
	// The very first start is slow on Windows: WebView2 sets up its profile for
	// several seconds before any page shows. The installer therefore starts
	// Bastion once with --warm, unseen, so that this happens while installing.
	warm := runtime.GOOS == "windows" && len(os.Args) > 1 && os.Args[1] == "--warm"
	if runtime.GOOS == "windows" {
		start := opts.OnStartup
		opts.OnStartup = func(ctx context.Context) {
			fitScreen(ctx, opts.Width, opts.Height)
			start(ctx)
		}
		// Until the page is there the window is empty: its title says why.
		opts.Title = "Bastion Terminal — запускается…"
		opts.OnDomReady = func(ctx context.Context) {
			wailsruntime.WindowSetTitle(ctx, "Bastion Terminal")
			if warm {
				time.AfterFunc(time.Second, func() { wailsruntime.Quit(ctx) }) // WebView2 finishes writing
			}
		}
	}
	if warm {
		opts.StartHidden = true
		time.AfterFunc(30*time.Second, func() { os.Exit(0) }) // the installer waits for this process
	}
	// Two windows would overwrite each other's server list: a second start
	// brings up the first window. BASTION_HOME means a separate set of data.
	if runtime.GOOS == "windows" && os.Getenv("BASTION_HOME") == "" && !warm {
		var ctx context.Context
		start := opts.OnStartup
		opts.OnStartup = func(c context.Context) {
			ctx = c
			start(c)
		}
		opts.SingleInstanceLock = &options.SingleInstanceLock{
			UniqueId: "bastion-terminal-desktop",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if ctx != nil {
					wailsruntime.WindowUnminimise(ctx)
					wailsruntime.Show(ctx)
				}
			},
		}
	}
	if err := wails.Run(opts); err != nil {
		fatal(err)
	}
}

// fitScreen opens the window maximised when it would not fit. Windows does not
// shrink it: on a laptop with 150% scaling (1280×720 points) the title bar with
// its buttons would end up above the edge of the screen.
func fitScreen(ctx context.Context, width, height int) {
	const taskbar = 48
	screens, err := wailsruntime.ScreenGetAll(ctx)
	if err != nil {
		return
	}
	for _, s := range screens {
		if s.IsCurrent && (s.Size.Width < width || s.Size.Height < height+taskbar) {
			wailsruntime.WindowMaximise(ctx)
			return
		}
	}
}

// webviewData is where WebView2 keeps its cache on Windows: the local profile,
// not the roaming one that company networks copy at every sign-in.
func webviewData() string {
	if h := os.Getenv("BASTION_HOME"); h != "" {
		return filepath.Join(h, "webview2")
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		dir := filepath.Join(d, config.AppName, "WebView2")
		// Terminal snippets, pinned folders and the look live in the page's
		// storage: bring them along from when the app was called Bastion.
		storage := filepath.Join("EBWebView", "Default", "Local Storage")
		if err := config.CarryOver(filepath.Join(d, config.OldName, "WebView2"), dir, storage); err != nil {
			log.Print("carry over the page's storage: ", err)
		}
		return dir
	}
	return "" // Wails' default
}

func windowsMessages() *windows.Messages {
	return &windows.Messages{
		InstallationRequired: "Для работы Bastion Terminal нужен компонент Microsoft WebView2. Нажмите «ОК», чтобы скачать и установить его. Это займёт около минуты, окно установки не появится.",
		UpdateRequired:       "Компонент Microsoft WebView2 устарел. Нажмите «ОК», чтобы обновить его. Это займёт около минуты, окно установки не появится.",
		MissingRequirements:  "Не хватает компонента Windows",
		Webview2NotInstalled: "Компонент WebView2 не установлен",
		Error:                "Ошибка",
		FailedToInstall:      "Не удалось установить WebView2. Проверьте интернет и попробуйте ещё раз.",
		DownloadPage:         "Для работы Bastion Terminal нужен компонент Microsoft WebView2. Нажмите «ОК», чтобы открыть страницу загрузки. Минимальная версия: ",
		PressOKToInstall:     "Нажмите «ОК», чтобы установить.",
		ContactAdmin:         "Для работы Bastion Terminal нужен компонент Microsoft WebView2. Попросите администратора компьютера установить его.",
		InvalidFixedWebview2: "Указанная копия WebView2 не подходит. Проверьте её версию и путь.",
		WebView2ProcessCrash: "Компонент WebView2 аварийно завершился. Запустите Bastion Terminal ещё раз.",
	}
}
