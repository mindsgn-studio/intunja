package desktop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
	"github.com/mindsgn-studio/intunja/locales"
	"github.com/mindsgn-studio/intunja/resources"
)

// Desktop is the native UI model and controller. It has no dependency on a
// running window so ui.NewTester can drive it headlessly.
type Desktop struct {
	mgr      *downloads.Manager
	version  string
	platform Platform
	updates  UpdateService
	post     func(func())
	ctx      *ui.Context

	rows     *ui.Signal[[]downloads.Row]
	selected *ui.Signal[string]
	filter   *ui.Signal[string]
	search   *ui.Signal[string]

	addOpen     *ui.Signal[bool]
	magnetInput *ui.Signal[string]
	addDest     *ui.Signal[string]

	settingsOpen  *ui.Signal[bool]
	setDir        *ui.Signal[string]
	setConcurrent *ui.Signal[string]
	setDownRate   *ui.Signal[string]
	setUpRate     *ui.Signal[string]
	setPort       *ui.Signal[string]
	setSeeding    *ui.Signal[bool]
	setStartLogin *ui.Signal[bool]
	setStartMin   *ui.Signal[bool]
	setCloseTray  *ui.Signal[bool]
	setNotify     *ui.Signal[bool]
	setTheme      *ui.Signal[string]

	updateVersion    *ui.Signal[string]
	updateNotes      *ui.Signal[string]
	updateProgress   *ui.Signal[float64]
	updateChecking   *ui.Signal[bool]
	updateInstalling *ui.Signal[bool]

	tourOpen     *ui.Signal[bool]
	tourStep     *ui.Signal[int]
	tourHole     *ui.Signal[ui.Rect]
	tourAdd      ui.Element
	tourTorrent  ui.Element
	tourSearch   ui.Element
	tourSettings ui.Element
}

// NewDesktop creates the UI controller from an already initialized manager.
func NewDesktop(mgr *downloads.Manager, version string, platform Platform, updates UpdateService) *Desktop {
	if platform == nil {
		platform = nativePlatform{}
	}
	if updates == nil {
		updates = &nativeUpdates{}
	}
	a := &Desktop{
		mgr:      mgr,
		version:  version,
		platform: platform,
		updates:  updates,
		post:     func(fn func()) { fn() },
	}
	a.rows = ui.NewSignalFunc(mgr.Snapshot(), func(x, y []downloads.Row) bool { return reflect.DeepEqual(x, y) })
	a.selected = ui.NewSignal("")
	a.filter = ui.NewSignal("all")
	a.search = ui.NewSignal("")

	a.addOpen = ui.NewSignal(false)
	a.magnetInput = ui.NewSignal("")
	a.addDest = ui.NewSignal("")

	a.settingsOpen = ui.NewSignal(false)
	a.setDir = ui.NewSignal("")
	a.setConcurrent = ui.NewSignal("")
	a.setDownRate = ui.NewSignal("")
	a.setUpRate = ui.NewSignal("")
	a.setPort = ui.NewSignal("")
	a.setSeeding = ui.NewSignal(true)
	a.setStartLogin = ui.NewSignal(false)
	a.setStartMin = ui.NewSignal(false)
	a.setCloseTray = ui.NewSignal(true)
	a.setNotify = ui.NewSignal(true)
	a.setTheme = ui.NewSignal(settings.ThemeSystem)

	a.updateVersion = ui.NewSignal("")
	a.updateNotes = ui.NewSignal("")
	a.updateProgress = ui.NewSignal(float64(0))
	a.updateChecking = ui.NewSignal(false)
	a.updateInstalling = ui.NewSignal(false)

	a.tourOpen = ui.NewSignal(!mgr.Settings().TourSeen)
	a.tourStep = ui.NewSignal(0)
	a.tourHole = ui.NewSignal(ui.Rect{})
	return a
}

// SetPost installs the function used to run UI updates from goroutines. In
// a window this is Window.Update; tests leave the synchronous default.
func (a *Desktop) SetPost(post func(func())) {
	if post != nil {
		a.post = post
	}
}

// Rows returns the current displayed rows (for tests and the tray updater).
func (a *Desktop) Rows() []downloads.Row { return a.rows.Peek() }

// Select shows the "All" list, clears the search and selects a torrent.
func (a *Desktop) Select(ih string) {
	a.filter.Set("all")
	a.search.Set("")
	a.selected.Set(ih)
}

// Refresh polls the manager, updates rows and sends completion
// notifications. In a window it runs on the main thread via Window.Update.
func (a *Desktop) Refresh() {
	if a.mgr.IsClosed() {
		return
	}
	rows, events := a.mgr.Poll()
	a.rows.Set(rows)
	a.handleEvents(events)
}

func (a *Desktop) handleEvents(events []downloads.Event) {
	if !a.mgr.Settings().Notifications {
		return
	}
	for _, ev := range events {
		if ev.Kind != downloads.EventCompleted {
			continue
		}
		title := locales.DownloadCompleteTitle()
		body := ev.Name
		id := "done/" + ev.InfoHash
		a.toastDesc(toastSuccess, title, body)
		go func() {
			if err := a.platform.Notify(id, title, body); err != nil {
				log.Printf("notification failed: %v", err)
			}
		}()
	}
}

// HandleOpenURL handles a magnet link from the OS (deep link or command line).
// External links prefill the Add dialog so the user confirms the magnet and
// its destination before anything is added.
func (a *Desktop) HandleOpenURL(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if !strings.HasPrefix(strings.ToLower(raw), "magnet:") {
		a.toast(toastWarning, locales.ErrorUnsupportedLink())
		return
	}
	a.magnetInput.Set(raw)
	a.addDest.Set("")
	a.addOpen.Set(true)
}

// HandlePaths adds .torrent files dropped on the window or passed on the
// command line. Other files produce a clear error.
func (a *Desktop) HandlePaths(paths []string) {
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(path), "magnet:") {
			a.HandleOpenURL(path)
			continue
		}
		if !strings.EqualFold(filepath.Ext(path), ".torrent") {
			a.toast(toastWarning, locales.ErrorUnsupportedFile(filepath.Base(path)))
			continue
		}
		if _, err := a.mgr.AddTorrentFile(path, ""); err != nil {
			a.toast(toastError, errorText(err))
			continue
		}
		a.afterChange()
		a.toast(toastSuccess, locales.TorrentAdded())
	}
}

func (a *Desktop) afterChange() {
	if a.mgr.IsClosed() {
		return
	}
	a.rows.Set(a.mgr.Snapshot())
}

func (a *Desktop) openAddDialog() {
	a.magnetInput.Set("")
	a.addDest.Set("")
	a.addOpen.Set(true)
}

func (a *Desktop) submitAdd() {
	raw := strings.TrimSpace(a.magnetInput.Get())
	if raw == "" {
		a.toast(toastError, locales.ErrorPasteMagnetFirst())
		return
	}
	if _, err := a.mgr.AddMagnet(raw, strings.TrimSpace(a.addDest.Get())); err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	a.addOpen.Set(false)
	a.afterChange()
	a.toast(toastSuccess, locales.TorrentAdded())
}

func (a *Desktop) pickAddDestination() {
	dir, err := a.platform.PickDirectory()
	if err != nil {
		a.toast(toastError, locales.ErrorOpenFolderPicker(errorText(err)))
		return
	}
	if dir != "" {
		a.addDest.Set(dir)
	}
}

func (a *Desktop) addTorrentFile() {
	path, err := a.platform.PickTorrentFile()
	if err != nil {
		a.toast(toastError, locales.ErrorOpenFilePicker(errorText(err)))
		return
	}
	if path == "" {
		return
	}
	if _, err := a.mgr.AddTorrentFile(path, ""); err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	a.afterChange()
	a.toast(toastSuccess, locales.TorrentAdded())
}

func (a *Desktop) startTorrent(ih string) {
	if err := a.mgr.Start(ih); err != nil {
		if errors.Is(err, downloads.ErrQueueFull) {
			a.toast(toastWarning, errorText(err))
		} else {
			a.toast(toastError, locales.ErrorStartTorrent(errorText(err)))
		}
		return
	}
	a.afterChange()
}

func (a *Desktop) stopTorrent(ih string) {
	if err := a.mgr.Stop(ih); err != nil {
		a.toast(toastError, locales.ErrorPauseTorrent(errorText(err)))
		return
	}
	a.afterChange()
}

func (a *Desktop) removeTorrent(row downloads.Row) {
	ok, deleteFiles, err := a.platform.ConfirmRemove(row.Name)
	if err != nil {
		a.toast(toastError, locales.ErrorOpenConfirmation(errorText(err)))
		return
	}
	if !ok {
		return
	}
	if err := a.mgr.Delete(row.InfoHash, deleteFiles); err != nil {
		a.toast(toastError, locales.ErrorRemoveTorrent(errorText(err)))
		return
	}
	if a.selected.Get() == row.InfoHash {
		a.selected.Set("")
	}
	a.afterChange()
	a.toast(toastSuccess, locales.TorrentRemoved())
}

func (a *Desktop) copyMagnet(row downloads.Row) {
	if row.Magnet == "" {
		a.toast(toastWarning, locales.ErrorNoMagnetStored())
		return
	}
	a.platform.CopyText(row.Magnet)
	a.toast(toastSuccess, locales.MagnetCopied())
}

func (a *Desktop) revealTorrent(ih string) {
	path := a.mgr.RevealTarget(ih)
	if err := a.platform.Reveal(path); err != nil {
		a.toast(toastError, locales.ErrorRevealInFileManager(errorText(err)))
	}
}

func (a *Desktop) openFolder(ih string) {
	path := a.mgr.Destination(ih)
	if err := a.platform.OpenPath(path); err != nil {
		a.toast(toastError, locales.ErrorOpenFolder(errorText(err)))
	}
}

func (a *Desktop) openSettings() {
	cur := a.mgr.Settings()
	a.setDir.Set(cur.DownloadDir)
	a.setConcurrent.Set(strconv.Itoa(cur.MaxConcurrent))
	a.setDownRate.Set(strconv.FormatInt(cur.MaxDownloadRateKBps, 10))
	a.setUpRate.Set(strconv.FormatInt(cur.MaxUploadRateKBps, 10))
	a.setPort.Set(strconv.Itoa(cur.IncomingPort))
	a.setSeeding.Set(cur.EnableSeeding)
	a.setStartLogin.Set(cur.StartAtLogin)
	a.setStartMin.Set(cur.StartMinimized)
	a.setCloseTray.Set(cur.CloseToTray)
	a.setNotify.Set(cur.Notifications)
	a.setTheme.Set(cur.Theme)
	// Reset update state when the dialog opens.
	a.updateVersion.Set("")
	a.updateNotes.Set("")
	a.updateProgress.Set(0)
	a.settingsOpen.Set(true)
}

func (a *Desktop) pickDownloadDir() {
	dir, err := a.platform.PickDirectory()
	if err != nil {
		a.toast(toastError, locales.ErrorOpenFolderPicker(errorText(err)))
		return
	}
	if dir != "" {
		a.setDir.Set(dir)
	}
}

func (a *Desktop) saveSettings() {
	parseNonNeg := func(label func() string, raw string) (int64, error) {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n < 0 {
			return 0, errors.New(locales.ErrorNonNegativeNumber(label()))
		}
		return n, nil
	}
	maxC, err := strconv.Atoi(strings.TrimSpace(a.setConcurrent.Get()))
	if err != nil {
		a.toast(toastError, locales.ErrorMaxConcurrentWhole())
		return
	}
	down, err := parseNonNeg(locales.DownloadLimitInputLabel, a.setDownRate.Get())
	if err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	up, err := parseNonNeg(locales.UploadLimitInputLabel, a.setUpRate.Get())
	if err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(a.setPort.Get()))
	if err != nil {
		a.toast(toastError, locales.ErrorIncomingPortWhole())
		return
	}
	dir := strings.TrimSpace(a.setDir.Get())
	if dir == "" {
		a.toast(toastError, locales.ErrorDownloadFolderEmpty())
		return
	}
	next := a.mgr.Settings()
	next.DownloadDir = dir
	next.MaxConcurrent = maxC
	next.MaxDownloadRateKBps = down
	next.MaxUploadRateKBps = up
	next.IncomingPort = port
	next.EnableSeeding = a.setSeeding.Get()
	next.StartAtLogin = a.setStartLogin.Get()
	next.StartMinimized = a.setStartMin.Get()
	next.CloseToTray = a.setCloseTray.Get()
	next.Notifications = a.setNotify.Get()
	next.Theme = a.setTheme.Get()
	if err := next.Validate(); err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	if err := a.mgr.ApplySettings(next); err != nil {
		a.toast(toastError, errorText(err))
		return
	}
	if err := a.platform.SetStartAtLogin(next.StartAtLogin); err != nil {
		log.Printf("set start at login: %v", err)
	}
	a.applyTheme(ui.Current(), next.Theme)
	a.settingsOpen.Set(false)
	a.afterChange()
	a.toast(toastSuccess, locales.SettingsSaved())
}

func (a *Desktop) applyTheme(c *ui.Context, theme string) {
	switch theme {
	case settings.ThemeDark:
		c.SetTheme(appDarkTheme)
	case settings.ThemeLight:
		c.SetTheme(appLightTheme)
	default:
		c.SetThemes(appLightTheme, appDarkTheme)
	}
}

const updateToastID = "update"

func (a *Desktop) checkForUpdates() {
	if a.updates == nil || !a.updates.Enabled() {
		a.toast(toastWarning, locales.UpdatesUnavailable())
		return
	}
	if a.updateChecking.Get() || a.updateInstalling.Get() {
		return
	}
	a.updateChecking.Set(true)
	a.updateVersion.Set("")
	a.updateNotes.Set("")
	a.addToast(ui.Toast{ID: updateToastID, Type: toastLoading, Title: locales.UpdateChecking(), Timeout: -1})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := a.updates.Check(ctx)
		a.post(func() {
			a.updateChecking.Set(false)
			if err != nil {
				a.addToast(ui.Toast{ID: updateToastID, Type: toastError, Title: locales.UpdateCheckFailedTitle(), Description: errorText(err), Timeout: toastLifetime})
				return
			}
			if info == nil {
				a.addToast(ui.Toast{ID: updateToastID, Type: toastSuccess, Title: locales.UpdateUpToDate(), Timeout: toastLifetime})
				return
			}
			a.updateVersion.Set(info.Version)
			a.updateNotes.Set(info.Notes)
			a.addToast(ui.Toast{ID: updateToastID, Type: toastInfo, Title: locales.UpdateAvailableTitle(info.Version), Description: locales.UpdateAvailableDescription(), Timeout: toastLifetime})
		})
	}()
}

func (a *Desktop) installUpdate() {
	if a.updates == nil || a.updateVersion.Get() == "" || a.updateInstalling.Get() {
		return
	}
	a.updateInstalling.Set(true)
	a.updateProgress.Set(0)
	a.addToast(ui.Toast{ID: updateToastID, Type: toastLoading, Title: locales.UpdateDownloading(), Timeout: -1})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		last := time.Time{}
		err := a.updates.Install(ctx, func(downloaded, total int64) {
			if total <= 0 || time.Since(last) < 150*time.Millisecond {
				return
			}
			last = time.Now()
			p := float64(downloaded) / float64(total)
			a.post(func() { a.updateProgress.Set(p) })
		})
		a.post(func() {
			a.updateInstalling.Set(false)
			if err != nil {
				a.addToast(ui.Toast{ID: updateToastID, Type: toastError, Title: locales.UpdateFailedTitle(), Description: errorText(err), Timeout: toastLifetime})
				return
			}
			a.updateProgress.Set(1)
			a.addToast(ui.Toast{ID: updateToastID, Type: toastSuccess, Title: locales.UpdateInstalled(), Timeout: toastLifetime})
			a.updates.Relaunch()
		})
	}()
}

func (a *Desktop) openReleases() {
	if err := a.platform.OpenURL("https://github.com/mindsgn-studio/intunja/releases"); err != nil {
		a.toast(toastError, locales.ErrorOpenReleases(errorText(err)))
	}
}

func (a *Desktop) openDataFolder() {
	dir := filepath.Dir(a.mgr.SettingsPath())
	if err := a.platform.OpenPath(dir); err != nil {
		a.toast(toastError, locales.ErrorOpenDataFolder(errorText(err)))
	}
}

type filterDef struct {
	id    string
	label func() string
}

var filters = []filterDef{
	{"all", locales.FilterAll},
	{"downloading", locales.StatusDownloading},
	{"completed", locales.StatusCompleted},
	{"paused", locales.StatusPaused},
	{"queued", locales.StatusQueued},
}

func statusLabel(status string) string {
	switch status {
	case downloads.StatusQueued:
		return locales.StatusQueued()
	case downloads.StatusFetching:
		return locales.StatusFetching()
	case downloads.StatusDownloading:
		return locales.StatusDownloading()
	case downloads.StatusSeeding:
		return locales.StatusSeeding()
	case downloads.StatusCompleted:
		return locales.StatusCompleted()
	case downloads.StatusPaused:
		return locales.StatusPaused()
	default:
		return status
	}
}

func themeLabel(theme string) string {
	switch theme {
	case settings.ThemeLight:
		return locales.ThemeLight()
	case settings.ThemeDark:
		return locales.ThemeDark()
	default:
		return locales.ThemeSystem()
	}
}

func matchesFilter(r downloads.Row, f string) bool {
	switch f {
	case "downloading":
		return r.Status == downloads.StatusDownloading || r.Status == downloads.StatusFetching
	case "completed":
		return r.Status == downloads.StatusCompleted || r.Status == downloads.StatusSeeding
	case "paused":
		return r.Status == downloads.StatusPaused
	case "queued":
		return r.Status == downloads.StatusQueued
	default:
		return true
	}
}

func filterRows(rows []downloads.Row, filter, query string) []downloads.Row {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]downloads.Row, 0, len(rows))
	for _, r := range rows {
		if !matchesFilter(r, filter) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(r.Name + " " + r.InfoHash)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	i := exp
	if i >= len(units) {
		i = len(units) - 1
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), units[i])
}

func formatRate(bps float32) string {
	return formatBytes(int64(bps)) + "/s"
}

func (a *Desktop) selectedRow() (downloads.Row, bool) {
	id := a.selected.Get()
	for _, r := range a.rows.Get() {
		if r.InfoHash == id {
			return r, true
		}
	}
	return downloads.Row{}, false
}

var (
	logoSVG      = ui.MustParseSVG(resources.Logo)
	brandStyle   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10))
	logoTile     = s.Of(s.Width(36), s.Height(36), s.Padding(5), s.Radius(8), s.Background(s.Hex("#091540")), s.Align(s.Center), s.Justify(s.Center))
	pageStyle    = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background))
	sideStyle    = s.Of(s.Width(210), s.NoShrink(true), s.Padding(14), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	mainStyle    = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(12), s.Padding(18))
	navStyle     = s.Of(s.Padding(8, 12), s.Radius(8), s.FontSize(14), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8))
	navActive    = s.Of(s.Background(s.Palette.Accent.Alpha(0.16)), s.FontWeight(s.Bold))
	headerStyle  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill))
	titleStyle   = s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
	mutedStyle   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	listStyle    = s.Of(s.Grow(1), s.MinWidth(0), s.Gap(8))
	rowStyle     = s.Of(s.Padding(12), s.Radius(10), s.Gap(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	rowSelected  = s.Of(s.BorderColor(s.Palette.Accent))
	rowTop       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill))
	rowName      = s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
	detailStyle  = s.Of(s.Width(330), s.NoShrink(true), s.Padding(14), s.Gap(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10))
	detailTitle  = s.Of(s.FontSize(17), s.FontWeight(s.Bold))
	actionRow    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	fileRowStyle = s.Of(s.Padding(8), s.Radius(8), s.Gap(4), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	fieldLabel   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	sectionTitle = s.Of(s.FontSize(14), s.FontWeight(s.Bold))
	dialogRow    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Justify(s.End), s.Width(s.Fill))
	settingsCol  = s.Of(s.Gap(8), s.Width(s.Fill))
	inputStyle   = s.Of(s.Width(s.Fill))
)

// View returns the root view function for ui.View and ui.NewTester.
func (a *Desktop) View() func() {
	return a.view
}

func (a *Desktop) view() {
	a.ctx = ui.Current()
	a.applyTheme(a.ctx, a.mgr.Settings().Theme)
	ui.ToastViewportBase(a.toastViewport, a.renderToast)
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.openAddDialog() })
	ui.Row().Style(pageStyle).OnFileDrop(func(files []string) { a.HandlePaths(files) }).Children(func() {
		a.sidebar()
		ui.Column().Style(mainStyle).Children(func() {
			a.header()
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Gap(12)).Children(func() {
				a.list()
				ui.Dynamic(func() {
					if _, ok := a.selectedRow(); ok {
						a.detailsPanel()
					}
				})
			})
			a.footer()
		})
	})
	a.addDialog()
	a.settingsDialog()
	a.spotlightTour()
	ui.AfterFrame(a.syncTourHole)
}

func (a *Desktop) sidebar() {
	ui.Column().Style(sideStyle).Children(func() {
		ui.Row().Style(brandStyle).Children(func() {
			ui.Row().Style(logoTile).Children(func() {
				ui.Image(logoSVG).Style(s.Width(26), s.Height(26)).Label(locales.BrandLogoLabel())
			})
			ui.Column().Children(func() {
				ui.Text(locales.AppName()).Style(s.FontSize(20), s.FontWeight(s.Bold))
				ui.Text(locales.Tagline()).Style(mutedStyle)
			})
		})
		ui.Box().Style(s.Height(8))
		for _, f := range filters {
			id, label := f.id, f.label
			ui.Button(label).Style(s.Dynamic(func() s.Attr {
				if a.filter.Get() == id {
					return s.Of(navStyle, navActive)
				}
				return navStyle
			})).OnClick(func() { a.filter.Set(id) }).Label(label)
		}
		ui.Box().Style(s.Grow(1))
		ui.Button(locales.SettingsTitle()).Style(navStyle).Ref(&a.tourSettings).OnClick(a.openSettings)
	})
}

func (a *Desktop) header() {
	ui.Row().Style(headerStyle).Children(func() {
		ui.Text(locales.DownloadsTitle()).Style(titleStyle)
		ui.SearchField(a.search).Ref(&a.tourSearch).Label(locales.SearchTorrents()).Placeholder(locales.SearchTorrents()).Style(s.Width(230))
		ui.PrimaryButton(locales.AddMagnet()).Ref(&a.tourAdd).OnClick(a.openAddDialog)
		ui.Button(locales.AddTorrent()).Ref(&a.tourTorrent).OnClick(a.addTorrentFile)
	})
}

func (a *Desktop) list() {
	filtered := ui.NewMemoFunc(func() []downloads.Row {
		return filterRows(a.rows.Get(), a.filter.Get(), a.search.Get())
	}, func(x, y []downloads.Row) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i].InfoHash != y[i].InfoHash || x[i].Name != y[i].Name || x[i].Status != y[i].Status ||
				x[i].Percent != y[i].Percent || x[i].Downloaded != y[i].Downloaded ||
				x[i].DownloadRate != y[i].DownloadRate || x[i].UploadRate != y[i].UploadRate ||
				x[i].Peers != y[i].Peers || len(x[i].Files) != len(y[i].Files) {
				return false
			}
		}
		return true
	})
	ui.ScrollView().Style(listStyle).Label(locales.TorrentsListLabel()).Children(func() {
		ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
			ui.Column().Style(s.Padding(24), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.EmptyTitle()).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(locales.EmptyDescription()).Style(mutedStyle)
			})
		})
		ui.For(filtered, func(r downloads.Row) string { return r.InfoHash }, func(r downloads.Row) {
			row := r
			ui.Column().Style(s.Dynamic(func() s.Attr {
				if a.selected.Get() == row.InfoHash {
					return s.Of(rowStyle, rowSelected)
				}
				return rowStyle
			})).OnClick(func() { a.selected.Set(row.InfoHash) }).Children(func() {
				ui.Row().Style(rowTop).Children(func() {
					ui.Text(row.Name).Style(rowName)
					ui.Badge(func() string { return statusLabel(row.Status) })
				})
				ui.ProgressBar(float64(row.Percent)/100).Label(locales.ProgressForLabel(row.Name)).Style(s.Height(7), s.Radius(4))
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
					ui.Text(locales.PercentValue(fmt.Sprintf("%.1f", row.Percent))).Style(mutedStyle)
					ui.Text(locales.TransferProgress(formatBytes(row.Downloaded), formatBytes(row.Size))).Style(mutedStyle)
					if row.DownloadRate > 0 {
						ui.Text(locales.DownloadRate(formatRate(row.DownloadRate))).Style(mutedStyle)
					}
					if row.UploadRate > 0 {
						ui.Text(locales.UploadRate(formatRate(row.UploadRate))).Style(mutedStyle)
					}
					ui.Text(locales.PeerCount(row.Peers))
				})
			})
		})
	})
}

func (a *Desktop) detailsPanel() {
	r, ok := a.selectedRow()
	if !ok {
		return
	}
	ui.Column().Style(detailStyle).Children(func() {
		ui.Text(r.Name).Style(detailTitle)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Badge(func() string { return statusLabel(r.Status) })
			ui.Text(locales.PercentValue(fmt.Sprintf("%.1f", r.Percent))).Style(mutedStyle)
		})
		ui.ProgressBar(float64(r.Percent)/100).Label(locales.SelectedProgressLabel()).Style(s.Height(8), s.Radius(4))
		ui.Text(locales.DetailsSize(formatBytes(r.Downloaded), formatBytes(r.Size))).Style(mutedStyle)
		ui.Text(locales.DetailsTransfer(formatRate(r.DownloadRate), formatRate(r.UploadRate))).Style(mutedStyle)
		ui.Text(locales.DetailsPeers(r.Peers, r.Seeders)).Style(mutedStyle)
		ui.Text(locales.DetailsDestination(r.Destination)).Style(mutedStyle)
		ui.Text(locales.DetailsInfoHash(r.InfoHash)).Style(mutedStyle)
		ih := r.InfoHash
		ui.Row().Style(actionRow).Children(func() {
			if r.Started && !r.Queued {
				ui.Button(locales.Pause()).OnClick(func() { a.stopTorrent(ih) })
			} else {
				ui.PrimaryButton(locales.Resume()).OnClick(func() { a.startTorrent(ih) })
			}
			ui.Button(locales.OpenFolder()).OnClick(func() { a.openFolder(ih) })
			ui.Button(locales.ShowInFolder()).OnClick(func() { a.revealTorrent(ih) })
		})
		ui.Row().Style(actionRow).Children(func() {
			ui.Button(locales.CopyMagnet()).Disabled(r.Magnet == "").OnClick(func() { a.copyMagnet(r) })
			ui.Button(locales.Remove()).OnClick(func() { a.removeTorrent(r) })
		})
		ui.Divider()
		ui.Text(locales.FilesTitle()).Style(sectionTitle)
		ui.Show(func() bool { return len(r.Files) == 0 }, func() {
			ui.Text(locales.FilesEmpty()).Style(mutedStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Gap(6)).Children(func() {
			ui.For(r.Files, func(f downloads.FileRow) string { return f.Path }, func(f downloads.FileRow) {
				file := f
				ui.Column().Style(fileRowStyle).Children(func() {
					ui.Text(filepath.Base(file.Path)).Style(s.FontSize(13), s.FontWeight(s.Bold))
					ui.Text(file.Path).Style(mutedStyle)
					ui.Text(locales.FileProgress(fmt.Sprintf("%.1f", file.Percent), formatBytes(file.Size))).Style(mutedStyle)
					if file.Started {
						ui.Button(locales.PauseFile()).OnClick(func() {
							if err := a.mgr.StopFile(ih, file.Path); err != nil {
								a.toast(toastError, locales.ErrorPauseFile(errorText(err)))
								return
							}
							a.afterChange()
						})
					} else {
						ui.Button(locales.StartFile()).OnClick(func() {
							if err := a.mgr.StartFile(ih, file.Path); err != nil {
								a.toast(toastError, locales.ErrorStartFile(errorText(err)))
								return
							}
							a.afterChange()
						})
					}
				})
			})
		})
	})
}

func (a *Desktop) footer() {
	ui.Text(func() string {
		down, up, active := a.mgr.ActiveSummary(a.rows.Get())
		return locales.FooterStatus(a.version, active, formatRate(down), formatRate(up))
	}).Style(mutedStyle)
}

func (a *Desktop) addDialog() {
	ui.Dialog(a.addOpen, func(panel ui.Element) {
		panel.Children(func() {
			ui.Text(locales.AddDialogTitle()).Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Text(locales.PasteMagnetLabel()).Style(fieldLabel)
			ui.TextInput(a.magnetInput).Label(locales.MagnetLinkLabel()).Placeholder(locales.MagnetPlaceholder()).Style(inputStyle)
			ui.Text(locales.AddDestinationLabel()).Style(fieldLabel)
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.TextInput(a.addDest).Label(locales.AddDestinationInputLabel()).Placeholder(locales.AddDestinationPlaceholder()).Style(s.Grow(1))
				ui.Button(locales.Browse()).OnClick(a.pickAddDestination)
			})
			ui.Row().Style(dialogRow).Children(func() {
				ui.Button(locales.Cancel()).OnClick(func() { a.addOpen.Set(false) })
				ui.PrimaryButton(locales.Add()).OnClick(a.submitAdd)
			})
		})
	})
}

func (a *Desktop) settingsDialog() {
	ui.Dialog(a.settingsOpen, func(panel ui.Element) {
		panel.Style(s.Width(760)).Children(func() {
			ui.Text(locales.SettingsTitle()).Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(20), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
				// Left column: storage, limits and desktop behaviour.
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
					ui.Text(locales.DownloadFolderLabel()).Style(fieldLabel)
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
						ui.TextInput(a.setDir).Label(locales.DownloadFolderLabel()).Style(s.Grow(1))
						ui.Button(locales.Browse()).OnClick(a.pickDownloadDir)
					})
					ui.Text(locales.MaxConcurrentLabel()).Style(fieldLabel)
					ui.TextInput(a.setConcurrent).Label(locales.ConcurrentInputLabel()).Style(s.Width(120))
					ui.Text(locales.DownloadLimitLabel()).Style(fieldLabel)
					ui.TextInput(a.setDownRate).Label(locales.DownloadLimitInputLabel()).Style(s.Width(160))
					ui.Text(locales.UploadLimitLabel()).Style(fieldLabel)
					ui.TextInput(a.setUpRate).Label(locales.UploadLimitInputLabel()).Style(s.Width(160))
					ui.Text(locales.IncomingPortLabel()).Style(fieldLabel)
					ui.TextInput(a.setPort).Label(locales.IncomingPortLabel()).Style(s.Width(160))
					ui.Switch(a.setSeeding, locales.SeedingEnabled())
					ui.Switch(a.setStartLogin, locales.StartAtLogin())
					ui.Switch(a.setStartMin, locales.StartMinimized())
					ui.Switch(a.setCloseTray, locales.CloseToTray())
					ui.Switch(a.setNotify, locales.NotificationsEnabled())
				})
				// Right column: appearance, updates and diagnostics.
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
					ui.Text(locales.ThemeLabel()).Style(fieldLabel)
					ui.SelectNamed(a.setTheme, []string{settings.ThemeSystem, settings.ThemeLight, settings.ThemeDark}, themeLabel).Label(locales.ThemeLabel())
					ui.Divider()
					ui.Text(locales.UpdatesTitle()).Style(sectionTitle)
					ui.Text(locales.CurrentVersion(a.version)).Style(mutedStyle)
					ui.Show(func() bool { return a.updateVersion.Get() != "" }, func() {
						ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
							ui.Text(locales.ReleaseNotes()).Style(fieldLabel)
							ui.ScrollView().Style(s.MaxHeight(110)).Children(func() {
								ui.Text(a.updateNotes).Style(s.FontSize(12))
							})
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.PrimaryButton(locales.InstallUpdate()).Disabled(func() bool { return a.updateInstalling.Get() }).OnClick(a.installUpdate)
								ui.Text(func() string {
									if a.updateInstalling.Get() {
										return locales.PercentValue(fmt.Sprintf("%.0f", a.updateProgress.Get()*100))
									}
									return ""
								}).Style(mutedStyle)
							})
						})
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Button(locales.CheckForUpdates()).Disabled(func() bool { return a.updateChecking.Get() || a.updateInstalling.Get() }).OnClick(a.checkForUpdates)
						ui.Button(locales.ReleasesPage()).OnClick(a.openReleases)
					})
					ui.Divider()
					ui.Text(locales.DiagnosticsTitle()).Style(sectionTitle)
					ui.Text(locales.SettingsFile(a.mgr.SettingsPath())).Style(mutedStyle)
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Button(locales.OpenDataFolder()).OnClick(a.openDataFolder)
						ui.Button(locales.AddTorrentFileButton()).OnClick(a.addTorrentFile)
					})
				})
			})
			ui.Row().Style(dialogRow).Children(func() {
				ui.Button(locales.Cancel()).OnClick(func() { a.settingsOpen.Set(false) })
				ui.PrimaryButton(locales.SaveSettings()).OnClick(a.saveSettings)
			})
		})
	})
}
