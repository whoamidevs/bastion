// Command Bastion is the desktop application (Wails). The CLI/TUI lives in cmd/bastion.
package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"bastion/internal/desktop"
)

//go:embed all:frontend/dist
var assets embed.FS

// Version is set by the linker in releases.
var Version = "0.2.0-dev"

func main() {
	app, err := desktop.New(Version)
	if err != nil {
		log.Fatal(err)
	}
	err = wails.Run(&options.App{
		Title:     "Bastion",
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
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			About: &mac.AboutInfo{
				Title:   "Bastion",
				Message: "SSH через Tor/прокси и харденинг серверов без потери доступа.\n" + Version,
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
