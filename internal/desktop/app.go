// Package desktop wires Intunja's native MyGo window, tray, dialogs,
// notifications and updater to the torrent manager.
package desktop

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/mindsgn-studio/intunja/internal/downloads"
	"github.com/mindsgn-studio/intunja/locales"
)

// Run starts the desktop application. It returns when the app quits.
func Run(version string) error {
	app := mygo.App
	app.SetName(locales.AppName())
	app.SetVersion(version)

	if !app.RequestSingleInstanceLock() {
		return nil
	}

	var (
		stateMu sync.Mutex
		uiMu    sync.Mutex
		desktop *Desktop
		win     *mygo.Window
		tray    *mygo.Tray
		logFile *os.File
		pending []func(*Desktop)
	)
	quitting := atomic.Bool{}
	stopTicker := make(chan struct{})
	stopOnce := sync.Once{}

	showWindow := func() {
		stateMu.Lock()
		w := win
		stateMu.Unlock()
		if w != nil && !w.IsDestroyed() {
			w.Show()
			w.Restore()
			w.Focus()
		}
	}
	withDesktop := func(fn func(*Desktop)) {
		uiMu.Lock()
		d := desktop
		if d == nil {
			pending = append(pending, fn)
			uiMu.Unlock()
			return
		}
		uiMu.Unlock()
		fn(d)
	}

	// Handlers registered before Run receive OS events that arrive early.
	app.OnOpenURL(func(raw string) {
		showWindow()
		withDesktop(func(d *Desktop) {
			if w := currentWindow(&stateMu, &win); w != nil {
				w.Update(func() { d.HandleOpenURL(raw) })
			} else {
				d.HandleOpenURL(raw)
			}
		})
	})
	app.OnOpenFiles(func(paths []string) {
		showWindow()
		withDesktop(func(d *Desktop) {
			if w := currentWindow(&stateMu, &win); w != nil {
				w.Update(func() { d.HandlePaths(paths) })
			} else {
				d.HandlePaths(paths)
			}
		})
	})
	app.OnSecondInstance(func(args []string, _ string) {
		showWindow()
		withDesktop(func(d *Desktop) {
			paths := filterLaunchArgs(args)
			if len(paths) == 0 {
				return
			}
			if w := currentWindow(&stateMu, &win); w != nil {
				w.Update(func() { d.HandlePaths(paths) })
			}
		})
	})
	app.OnNotificationClick(func(id string) {
		showWindow()
		if strings.HasPrefix(id, "done/") {
			ih := strings.TrimPrefix(id, "done/")
			withDesktop(func(d *Desktop) {
				if w := currentWindow(&stateMu, &win); w != nil {
					w.Update(func() { d.Select(ih) })
				}
			})
		}
	})
	app.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			showWindow()
		}
	})
	app.OnWindowAllClosed(func() {
		uiMu.Lock()
		d := desktop
		uiMu.Unlock()
		if d == nil || !d.mgr.Settings().CloseToTray {
			app.Quit()
		}
	})
	app.OnBeforeQuit(func(e *mygo.QuitEvent) {
		quitting.Store(true)
	})
	app.OnLocaleChanged(func(string) {
		if w := currentWindow(&stateMu, &win); w != nil && !w.IsDestroyed() {
			w.SetTitle(locales.AppName())
		}
		uiMu.Lock()
		d := desktop
		uiMu.Unlock()
		if d == nil {
			return
		}
		setupAppMenu(&stateMu, &win, d, app)
		stateMu.Lock()
		t := tray
		stateMu.Unlock()
		if t != nil {
			t.SetMenu(setupTrayMenu(&stateMu, &win, d, app))
			t.SetToolTip(locales.AppName())
		}
	})

	app.WhenReady(func() {
		dataDir, err := app.Path(mygo.PathUserData)
		if err != nil || dataDir == "" {
			mygo.Dialog.Error(locales.StartupErrorTitle(), locales.ErrorUserDataDir(errString(err)))
			app.Quit()
			return
		}
		logsDir, err := app.Path(mygo.PathLogs)
		if err != nil || logsDir == "" {
			logsDir = dataDir
		}
		if f, err := os.OpenFile(filepath.Join(logsDir, "intunja-desktop.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			logFile = f
			log.SetOutput(io.MultiWriter(os.Stderr, f))
		} else {
			log.Printf("could not open log file: %v", err)
		}
		log.Printf("Intunja desktop %s starting; user data %s", version, dataDir)

		downloadsBase, derr := app.Path(mygo.PathDownloads)
		if derr != nil || downloadsBase == "" {
			downloadsBase = filepath.Join(dataDir, "downloads")
		}
		mgr, err := downloads.New(downloads.Config{
			SettingsPath: filepath.Join(dataDir, "settings.json"),
			DBPath:       filepath.Join(dataDir, "intunja.db"),
			TorrentDir:   filepath.Join(dataDir, "torrents"),
			DownloadDir:  filepath.Join(downloadsBase, "Intunja"),
		})
		if err != nil {
			log.Printf("startup failed: %v", err)
			mygo.Dialog.Error(locales.StartupErrorTitle(), err.Error())
			app.Quit()
			return
		}
		platform := nativePlatform{window: func() *mygo.Window {
			stateMu.Lock()
			defer stateMu.Unlock()
			return win
		}}
		d := NewDesktop(mgr, version, platform, &nativeUpdates{})
		uiMu.Lock()
		desktop = d
		queued := append([]func(*Desktop){}, pending...)
		pending = nil
		uiMu.Unlock()

		s := mgr.Settings()
		startHidden := s.StartMinimized || app.WasOpenedAtLogin()
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:           locales.AppName(),
			Width:           1120,
			Height:          740,
			MinWidth:        840,
			MinHeight:       540,
			Hidden:          startHidden,
			StateKey:        "main",
			BackgroundColor: "light-dark(#F4F7FF, #091540)",
			Content:         ui.View(d.View()),
		})
		stateMu.Lock()
		win = w
		stateMu.Unlock()
		d.SetPost(func(fn func()) { w.Update(fn) })

		w.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting || quitting.Load() {
				return
			}
			if d.mgr.Settings().CloseToTray {
				e.PreventDefault()
				w.Hide()
			}
		})
		w.OnFileDrop(func(e *mygo.FileDropEvent) {
			paths := append([]string(nil), e.Paths...)
			w.Update(func() { d.HandlePaths(paths) })
		})

		// Sync the start-at-login registration with the saved preference,
		// but only for installed apps so development builds do not write
		// launcher entries.
		if app.IsPackaged() && app.OpenAtLogin() != s.StartAtLogin {
			if err := app.SetOpenAtLogin(s.StartAtLogin); err != nil {
				log.Printf("sync start at login: %v", err)
			}
		}

		setupAppMenu(&stateMu, &win, d, app)
		if t, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "main",
			Icon:    loadTrayIcon(app),
			ToolTip: locales.AppName(),
			Menu:    setupTrayMenu(&stateMu, &win, d, app),
		}); err != nil {
			log.Printf("tray unavailable: %v", err)
		} else {
			stateMu.Lock()
			tray = t
			stateMu.Unlock()
		}

		for _, fn := range queued {
			fn(d)
		}

		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stopTicker:
					return
				case <-ticker.C:
					stateMu.Lock()
					ww := win
					stateMu.Unlock()
					if ww == nil || ww.IsDestroyed() {
						return
					}
					ww.Update(func() {
						d.Refresh()
						rows := d.Rows()
						down, up, active := d.mgr.ActiveSummary(rows)
						stateMu.Lock()
						tt := tray
						stateMu.Unlock()
						if tt != nil {
							tt.SetToolTip(locales.TrayTooltip(active, formatRate(down), formatRate(up)))
						}
					})
				}
			}
		}()
	})

	app.OnQuit(func() {
		stopOnce.Do(func() { close(stopTicker) })
		uiMu.Lock()
		d := desktop
		uiMu.Unlock()
		if d != nil {
			if err := d.mgr.Close(); err != nil {
				log.Printf("close downloads: %v", err)
			}
		}
		stateMu.Lock()
		t := tray
		stateMu.Unlock()
		if t != nil {
			t.Destroy()
		}
		if logFile != nil {
			_ = logFile.Close()
		}
	})

	return app.Run()
}

func currentWindow(mu *sync.Mutex, win **mygo.Window) *mygo.Window {
	mu.Lock()
	defer mu.Unlock()
	return *win
}

func errString(err error) string {
	if err == nil {
		return locales.UnknownError()
	}
	return err.Error()
}

func filterLaunchArgs(args []string) []string {
	var out []string
	for _, a := range args {
		a = strings.TrimSpace(a)
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		lower := strings.ToLower(a)
		if strings.HasPrefix(lower, "magnet:") || strings.HasSuffix(lower, ".torrent") {
			out = append(out, a)
		} else if info, err := os.Stat(a); err == nil && !info.IsDir() {
			out = append(out, a)
		}
	}
	return out
}

func loadTrayIcon(app *mygo.Application) []byte {
	if dir, err := app.Path(mygo.PathResources); err == nil && dir != "" {
		for _, name := range []string{"tray.png", "icon.png"} {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && len(b) > 0 {
				return b
			}
		}
	}
	return nil
}

func setupAppMenu(mu *sync.Mutex, win **mygo.Window, d *Desktop, app *mygo.Application) {
	withWin := func(fn func(*mygo.Window)) {
		w := currentWindow(mu, win)
		if w != nil {
			w.Update(func() { fn(w) })
		}
	}
	app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: locales.MenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuAddMagnet(), Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) {
				withWin(func(w *mygo.Window) { d.openAddDialog() })
			}},
			{Label: locales.MenuAddTorrentFile(), Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) {
				withWin(func(w *mygo.Window) { d.addTorrentFile() })
			}},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}

func setupTrayMenu(mu *sync.Mutex, win **mygo.Window, d *Desktop, app *mygo.Application) *mygo.Menu {
	show := func() {
		w := currentWindow(mu, win)
		if w != nil {
			w.Show()
			w.Restore()
			w.Focus()
		}
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: locales.TrayShow(), Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
		mygo.Separator(),
		{Label: locales.MenuAddMagnet(), Click: func(*mygo.MenuItem, *mygo.Window) {
			show()
			if w := currentWindow(mu, win); w != nil {
				w.Update(func() { d.openAddDialog() })
			}
		}},
		{Label: locales.MenuAddTorrentFile(), Click: func(*mygo.MenuItem, *mygo.Window) {
			show()
			if w := currentWindow(mu, win); w != nil {
				w.Update(func() { d.addTorrentFile() })
			}
		}},
		{Label: locales.MenuSettings(), Click: func(*mygo.MenuItem, *mygo.Window) {
			show()
			if w := currentWindow(mu, win); w != nil {
				w.Update(func() { d.openSettings() })
			}
		}},
		mygo.Separator(),
		{Label: locales.TrayQuit(), Click: func(*mygo.MenuItem, *mygo.Window) { app.Quit() }},
	})
}
