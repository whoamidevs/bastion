package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"bastion/internal/config"
	"bastion/internal/inventory"
	"bastion/internal/sshx"
	"bastion/internal/transport"
	"bastion/internal/update"
)

// UpdateInfo is a newer version of Bastion, for the UI.
type UpdateInfo struct {
	Version string `json:"version"`
	Notes   string `json:"notes"` // Markdown
	Page    string `json:"page"`
	Size    int64  `json:"size"`
	Ready   bool   `json:"ready"` // the file for this system is published
}

// UpdateProgress is the payload of "update:progress".
type UpdateProgress struct {
	Done       int64 `json:"done"`
	Total      int64 `json:"total"`
	Installing bool  `json:"installing"`
}

// updateFeed replaces GitHub in the tests of the built app.
func updateFeed() string { return os.Getenv("BASTION_UPDATE_URL") }

// updateDir holds the downloaded file until it is installed.
func (a *App) updateDir() string {
	if d, err := os.UserCacheDir(); err == nil && os.Getenv("BASTION_HOME") == "" {
		return filepath.Join(d, config.AppName, "Updates")
	}
	return filepath.Join(a.paths.Dir, "updates")
}

// updateClient goes to GitHub: directly (or through the system's proxy), and in
// Tor-only mode through Tor. attempt picks another Tor circuit.
func (a *App) updateClient(ctx context.Context, attempt int) (*http.Client, error) {
	a.mu.Lock()
	torOnly, socks, timeout := a.settings.TorOnly, a.settings.TorSocks, a.settings.ConnectTimeout
	a.mu.Unlock()
	if !torOnly {
		return &http.Client{}, nil
	}
	if _, err := a.ensureTor(ctx, nil); err != nil {
		return nil, err
	}
	socks = transport.ResolveTorSocks(socks)
	if err := checkTorSocks(socks); err != nil {
		return nil, err
	}
	c, err := transport.HTTPClient([]inventory.Hop{{Kind: inventory.HopTor, Isolate: true}}, transport.Options{TorSocks: socks, ConnectTimeout: timeout, IsolationKey: fmt.Sprintf("update-%d", attempt), TorOnly: true})
	if err != nil {
		return nil, err
	}
	c.Timeout = 0 // a download through Tor takes minutes
	return c, nil
}

// CheckUpdate looks for a newer version and returns nil when there is none.
// It is called at every start and by the button in the settings.
func (a *App) CheckUpdate() (*UpdateInfo, error) {
	if !update.Supported() || (a.ctx != nil && runtime.Environment(a.ctx).BuildType == "dev") {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute) // Tor may have to start first
	defer cancel()
	var rel *update.Release
	var err error
	// GitHub limits requests by address, and a Tor exit is shared by many.
	for attempt := 0; attempt < 3; attempt++ {
		var c *http.Client
		if c, err = a.updateClient(ctx, attempt); err != nil {
			return nil, err
		}
		rctx, done := context.WithTimeout(ctx, 45*time.Second)
		rel, err = update.Latest(rctx, c, updateFeed())
		done()
		if err == nil || c.Transport == nil {
			break
		}
	}
	if err != nil {
		return nil, &sshx.UserError{Msg: "Не удалось узнать, есть ли новая версия.", Hint: "Проверьте интернет и попробуйте ещё раз.", Raw: err.Error(), Err: err}
	}
	if !update.Newer(rel.Version, a.version) {
		return nil, nil
	}
	a.mu.Lock()
	a.release = rel
	a.mu.Unlock()
	info := &UpdateInfo{Version: rel.Version, Notes: rel.Notes, Page: rel.Page}
	if rel.File != nil {
		info.Ready, info.Size = true, rel.File.Size
	}
	return info, nil
}

// updateBlocker names work that closing Bastion would break.
func (a *App) updateBlocker() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	busy := ""
	for _, title := range a.applying {
		busy = title
	}
	for _, rs := range a.runs {
		if t := a.activeRunLocked(rs.serverID); t != "" {
			busy = t
		}
	}
	if busy != "" {
		return &sshx.UserError{Msg: "Сейчас на сервере применяется «" + busy + "».", Hint: "Дождитесь конца и подтвердите изменения, потом обновите Bastion Terminal."}
	}
	if len(a.xfers) > 0 {
		return &sshx.UserError{Msg: "Сейчас передаются файлы.", Hint: "Дождитесь конца передачи, потом обновите Bastion Terminal."}
	}
	return nil
}

// InstallUpdate downloads the version CheckUpdate found, puts it in place of
// this one and restarts Bastion. Progress arrives as "update:progress".
func (a *App) InstallUpdate() error {
	a.mu.Lock()
	rel := a.release
	if rel == nil || rel.File == nil || a.updateCancel != nil {
		a.mu.Unlock()
		return errors.New("обновление уже идёт или новой версии нет")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.updateCancel = cancel
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.updateCancel = nil
		a.mu.Unlock()
	}()

	if err := a.updateBlocker(); err != nil {
		return err
	}
	if err := update.Check(); err != nil {
		return updateError(err)
	}
	file, err := a.downloadUpdate(ctx, rel.File)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("отменено")
		}
		return updateError(err)
	}
	if err := a.updateBlocker(); err != nil { // started while it was downloading
		return err
	}
	a.emit("update:progress", UpdateProgress{Done: rel.File.Size, Total: rel.File.Size, Installing: true})
	if err := update.Install(file, rel.Version); err != nil {
		return updateError(err)
	}
	if goruntime.GOOS != "windows" { // there the installer is running from it
		_ = os.RemoveAll(a.updateDir())
	}
	time.AfterFunc(500*time.Millisecond, func() {
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	})
	return nil
}

func (a *App) downloadUpdate(ctx context.Context, f *update.File) (string, error) {
	c, err := a.updateClient(ctx, 0)
	if err != nil {
		return "", err
	}
	var last time.Time
	return update.Download(ctx, c, f, a.updateDir(), func(done int64) {
		if time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			a.emit("update:progress", UpdateProgress{Done: done, Total: f.Size})
		}
	})
}

// CancelUpdate stops the download.
func (a *App) CancelUpdate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updateCancel != nil {
		a.updateCancel()
	}
}

func updateError(err error) error {
	var ue *sshx.UserError
	var e *update.Error
	switch {
	case errors.As(err, &ue):
		return err
	case errors.As(err, &e):
		return &sshx.UserError{Msg: e.Msg, Hint: e.Hint, Raw: e.Raw, Err: err}
	}
	return &sshx.UserError{Msg: "Не удалось скачать новую версию.", Hint: "Проверьте интернет и попробуйте ещё раз.", Raw: err.Error(), Err: err}
}
