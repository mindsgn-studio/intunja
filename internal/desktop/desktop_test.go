package desktop

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
)

type fakePlatform struct {
	mu            sync.Mutex
	notifications []string
	opened        []string
	revealed      []string
	copied        []string
	pickedDir     string
	pickedFile    string
	confirmOK     bool
	confirmDelete bool
	loginSet      []bool
	relaunch      bool
}

func (p *fakePlatform) Notify(id, title, body string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.notifications = append(p.notifications, id+"|"+title+"|"+body)
	return nil
}
func (p *fakePlatform) SetStartAtLogin(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loginSet = append(p.loginSet, on)
	return nil
}
func (p *fakePlatform) OpenPath(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened = append(p.opened, path)
	return nil
}
func (p *fakePlatform) Reveal(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revealed = append(p.revealed, path)
	return nil
}
func (p *fakePlatform) OpenURL(url string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened = append(p.opened, url)
	return nil
}
func (p *fakePlatform) CopyText(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.copied = append(p.copied, text)
}
func (p *fakePlatform) PickDirectory() (string, error)   { return p.pickedDir, nil }
func (p *fakePlatform) PickTorrentFile() (string, error) { return p.pickedFile, nil }
func (p *fakePlatform) ConfirmRemove(name string) (bool, bool, error) {
	return p.confirmOK, p.confirmDelete, nil
}
func (p *fakePlatform) Relaunch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.relaunch = true
}

type fakeUpdater struct {
	enabled    bool
	info       *UpdateInfo
	checkErr   error
	installErr error
	checked    bool
	installed  bool
	relaunched bool
}

func (u *fakeUpdater) Enabled() bool { return u.enabled }
func (u *fakeUpdater) Check(context.Context) (*UpdateInfo, error) {
	u.checked = true
	return u.info, u.checkErr
}
func (u *fakeUpdater) Install(_ context.Context, progress func(int64, int64)) error {
	if progress != nil {
		progress(50, 100)
	}
	if u.installErr != nil {
		return u.installErr
	}
	u.installed = true
	return nil
}
func (u *fakeUpdater) Relaunch() { u.relaunched = true }

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func newTestManager(t *testing.T) *downloads.Manager {
	return newTestManagerWithTour(t, true)
}

func newTestManagerWithTour(t *testing.T, tourSeen bool) *downloads.Manager {
	t.Helper()
	dir := t.TempDir()
	s := settings.Defaults(filepath.Join(dir, "downloads"))
	s.IncomingPort = freePort(t)
	s.MaxConcurrent = 2
	s.TourSeen = tourSeen
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	sp := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(sp, data, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := downloads.New(downloads.Config{
		SettingsPath: sp,
		DBPath:       filepath.Join(dir, "intunja.db"),
		TorrentDir:   filepath.Join(dir, "torrents"),
		DownloadDir:  filepath.Join(dir, "downloads"),
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

const desktopHash = "0123456789abcdef0123456789abcdef01234567"

func TestDesktopEmptyStateAndAddMagnetValidation(t *testing.T) {
	m := newTestManager(t)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()

	if !tt.HasText("No torrents here") {
		t.Fatalf("empty state missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("Intunja 1.2.3") {
		t.Fatalf("version footer missing; texts: %v", tt.Texts())
	}
	if tt.HasText("Details") {
		t.Fatalf("details panel should be hidden with no torrent selected; texts: %v", tt.Texts())
	}
	if err := tt.Click("Add magnet"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Add torrent") {
		t.Fatal("add dialog did not open")
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Paste a magnet link first.") {
		t.Fatalf("empty magnet validation missing; texts: %v", tt.Texts())
	}
	// Toasts show at the top right.
	tt.Advance(400 * time.Millisecond)
	if r, ok := tt.Find("Paste a magnet link first."); !ok {
		t.Fatal("could not find the toast")
	} else if r.X < 700 || r.Y > 40 || r.X+r.W > 1110 {
		t.Fatalf("toast rect %+v is not at the top right", r)
	}
	if err := tt.Focus("Magnet link"); err != nil {
		t.Fatal(err)
	}
	tt.Type("magnet:?xt=urn:btih:" + desktopHash)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Torrent added") {
		t.Fatalf("success toast missing; texts: %v", tt.Texts())
	}
	if got := len(m.Snapshot()); got != 1 {
		t.Fatalf("torrent count = %d, want 1", got)
	}
	// Wait for the toasts to close before clicking the toolbar again.
	tt.Advance(5 * time.Second)
	if tt.HasText("Torrent added") {
		t.Fatal("toast did not close after its time")
	}
	// Duplicate magnet keeps the dialog open and shows an error toast.
	if err := tt.Click("Add magnet"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("Magnet link"); err != nil {
		t.Fatal(err)
	}
	tt.Type("magnet:?xt=urn:btih:" + desktopHash)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasTextContaining(tt.Texts(), "already in the list") {
		t.Fatalf("duplicate error toast missing; texts: %v", tt.Texts())
	}
}

func hasTextContaining(texts []string, sub string) bool {
	for _, text := range texts {
		if strings.Contains(text, sub) {
			return true
		}
	}
	return false
}

func TestDesktopAddDestinationBrowse(t *testing.T) {
	m := newTestManager(t)
	dir := filepath.Join(t.TempDir(), "chosen")
	plat := &fakePlatform{pickedDir: dir}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()

	if err := tt.Click("Add magnet"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Browse…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("Magnet link"); err != nil {
		t.Fatal(err)
	}
	tt.Type("magnet:?xt=urn:btih:" + desktopHash)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	rows := m.Snapshot()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Destination != dir {
		t.Fatalf("destination = %q, want %q", rows[0].Destination, dir)
	}
}

func TestDesktopFilterSearchAndDetailsActions(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.AddMagnet("magnet:?xt=urn:btih:"+desktopHash, ""); err != nil {
		t.Fatal(err)
	}
	plat := &fakePlatform{confirmOK: true}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	row := m.Snapshot()[0]
	if !tt.HasText(row.Name) {
		t.Fatalf("row name %q missing; texts: %v", row.Name, tt.Texts())
	}
	if !tt.HasText("Fetching metadata") {
		t.Fatalf("status missing; texts: %v", tt.Texts())
	}
	if err := tt.Click(row.Name); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Pause") || !tt.HasText("Copy magnet") {
		t.Fatalf("details actions missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Paused") {
		t.Fatalf("paused status missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Resume"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Copy magnet"); err != nil {
		t.Fatal(err)
	}
	if len(plat.copied) != 1 || plat.copied[0] != "magnet:?xt=urn:btih:"+desktopHash {
		t.Fatalf("copied = %v", plat.copied)
	}
	if err := tt.Click("Open folder"); err != nil {
		t.Fatal(err)
	}
	if len(plat.opened) != 1 {
		t.Fatalf("opened = %v", plat.opened)
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if len(m.Snapshot()) != 0 {
		t.Fatal("torrent not removed after confirmation")
	}
	if !tt.HasText("No torrents here") {
		t.Fatalf("empty state missing after remove; texts: %v", tt.Texts())
	}
}

func TestDesktopSettingsToggleAndUpdateFlow(t *testing.T) {
	m := newTestManager(t)
	plat := &fakePlatform{}
	up := &fakeUpdater{enabled: true, info: &UpdateInfo{Version: "9.9.9", Notes: "Fixes"}}
	a := NewDesktop(m, "1.2.3", plat, up)
	posted := make(chan func(), 8)
	a.SetPost(func(fn func()) { posted <- fn })
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()

	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Settings") || !tt.HasText("Current version: 1.2.3") {
		t.Fatalf("settings dialog missing content; texts: %v", tt.Texts())
	}
	if err := tt.Click("Show completion notifications"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Settings saved") {
		t.Fatalf("settings saved toast missing; texts: %v", tt.Texts())
	}
	if m.Settings().Notifications {
		t.Fatal("notifications setting was not saved as false")
	}
	if len(plat.loginSet) == 0 {
		t.Fatal("start-at-login was not synced")
	}

	// Reopen settings and run the update check.
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Checking for updates…") {
		t.Fatalf("update loading toast missing; texts: %v", tt.Texts())
	}
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("update result was not posted")
	}
	tt.Frame()
	if !tt.HasText("Version 9.9.9 is available.") {
		t.Fatalf("update toast missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Install update"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for !up.relaunched {
		select {
		case fn := <-posted:
			fn()
		case <-deadline:
			t.Fatal("install result was not posted")
		}
	}
	tt.Frame()
	if !up.installed || !up.relaunched {
		t.Fatalf("update not installed/relaunched: installed=%v relaunched=%v", up.installed, up.relaunched)
	}
	if !tt.HasText("Update installed. Restarting…") {
		t.Fatalf("install toast missing; texts: %v", tt.Texts())
	}
}

func TestDesktopUpdatesDisabledAndErrors(t *testing.T) {
	m := newTestManager(t)
	plat := &fakePlatform{}
	up := &fakeUpdater{enabled: false}
	a := NewDesktop(m, "1.2.3", plat, up)
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Updates are not available in this build.") {
		t.Fatalf("disabled update toast missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	// A magnet from an OS deep link opens the Add dialog and is not added
	// until the user confirms.
	a.HandleOpenURL("magnet:?xt=urn:btih:" + desktopHash)
	tt.Frame()
	if len(m.Snapshot()) != 0 {
		t.Fatal("deep-link magnet was added without confirmation")
	}
	if !tt.HasText("Add torrent") {
		t.Fatalf("deep-link add dialog missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Torrent added") {
		t.Fatalf("deep-link add notice missing after confirmation; texts: %v", tt.Texts())
	}
	if len(m.Snapshot()) != 1 {
		t.Fatalf("torrent count = %d, want 1 after confirmation", len(m.Snapshot()))
	}
	a.HandleOpenURL("https://example.com")
	a.Refresh()
	tt.Frame()
}

func TestDesktopPathHandlingAndSettingsErrors(t *testing.T) {
	m := newTestManager(t)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{enabled: false})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()

	a.HandlePaths([]string{"/tmp/not-a-torrent.txt"})
	tt.Frame()
	if !hasTextContaining(tt.Texts(), "Unsupported file") {
		t.Fatalf("unsupported file toast missing; texts: %v", tt.Texts())
	}
	// A missing torrent file gives an error toast.
	a.HandlePaths([]string{"/tmp/does-not-exist.torrent"})
	tt.Frame()
	if !hasTextContaining(tt.Texts(), "invalid torrent source") {
		t.Fatalf("missing file toast missing; texts: %v", tt.Texts())
	}

	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("Concurrent downloads"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("0")
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	// The settings dialog re-validates; either inline error or normalized value.
	if a.mgr.Settings().MaxConcurrent < 1 {
		t.Fatal("invalid concurrent count persisted")
	}
}

func TestDesktopCompletionNotifications(t *testing.T) {
	m := newTestManager(t)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	a.handleEvents([]downloads.Event{{Kind: downloads.EventCompleted, InfoHash: desktopHash, Name: "Example"}})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		plat.mu.Lock()
		n := len(plat.notifications)
		plat.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	plat.mu.Lock()
	if len(plat.notifications) != 1 || plat.notifications[0] != "done/"+desktopHash+"|Download complete|Example" {
		t.Fatalf("notifications = %v", plat.notifications)
	}
	plat.mu.Unlock()
	// Disabled notifications produce nothing.
	next := m.Settings()
	next.Notifications = false
	if err := m.ApplySettings(next); err != nil {
		t.Fatal(err)
	}
	a.handleEvents([]downloads.Event{{Kind: downloads.EventCompleted, InfoHash: desktopHash, Name: "Example"}})
	time.Sleep(50 * time.Millisecond)
	plat.mu.Lock()
	if len(plat.notifications) != 1 {
		t.Fatalf("disabled notification was sent: %v", plat.notifications)
	}
	plat.mu.Unlock()
}

func TestDesktopSpotlightTourFirstRunAndSkip(t *testing.T) {
	m := newTestManagerWithTour(t, false)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("1 of 4") || !tt.HasText("Add a download") || !tt.HasText("Skip") || !tt.HasText("Next") {
		t.Fatalf("first tour step missing; texts: %v", tt.Texts())
	}
	if err := tt.Click("Skip"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("1 of 4") || tt.HasText("Add a download") {
		t.Fatalf("tour did not close after Skip; texts: %v", tt.Texts())
	}
	if !m.Settings().TourSeen {
		t.Fatal("skip did not mark the tour as seen")
	}

	// A returning user does not see the tour again.
	a2 := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt2 := ui.NewTester(a2.View(), 1120, 740)
	defer tt2.Close()
	tt2.Frame()
	if tt2.HasText("1 of 4") || tt2.HasText("Add a download") {
		t.Fatalf("tour showed again for a returning user; texts: %v", tt2.Texts())
	}
}

func TestDesktopSpotlightTourComplete(t *testing.T) {
	m := newTestManagerWithTour(t, false)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	tt.Frame()

	stepTitles := []string{"Open a .torrent file", "Find a torrent", "Make it yours"}
	for i, title := range stepTitles {
		if err := tt.Click("Next"); err != nil {
			t.Fatalf("step %d Next: %v", i+1, err)
		}
		tt.Frame()
		wantCount := []string{"2 of 4", "3 of 4", "4 of 4"}[i]
		if !tt.HasText(wantCount) || !tt.HasText(title) {
			t.Fatalf("step %d content missing (%q, %q); texts: %v", i+1, wantCount, title, tt.Texts())
		}
	}
	if tt.HasText("Skip") {
		t.Fatalf("Skip should be hidden on the last step; texts: %v", tt.Texts())
	}
	if !tt.HasText("Done") {
		t.Fatalf("Done button missing on the last step; texts: %v", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("4 of 4") || tt.HasText("Make it yours") {
		t.Fatalf("tour did not close after Done; texts: %v", tt.Texts())
	}
	if !m.Settings().TourSeen {
		t.Fatal("Done did not mark the tour as seen")
	}
}

func TestDesktopSpotlightTourKeyboard(t *testing.T) {
	m := newTestManagerWithTour(t, false)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	tt.Frame()

	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.HasText("2 of 4") || !tt.HasText("Open a .torrent file") {
		t.Fatalf("Right arrow did not move to step 2; texts: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !tt.HasText("1 of 4") || !tt.HasText("Add a download") {
		t.Fatalf("Left arrow did not move back to step 1; texts: %v", tt.Texts())
	}

	// Escape skips and records the tour as seen.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("1 of 4") {
		t.Fatalf("Escape did not close the tour; texts: %v", tt.Texts())
	}
	if !m.Settings().TourSeen {
		t.Fatal("Escape did not mark the tour as seen")
	}
}

func TestDesktopSpotlightTourTargetClickThrough(t *testing.T) {
	m := newTestManagerWithTour(t, false)
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()
	tt.Frame()

	// The highlighted control stays usable through the cutout.
	if err := tt.Click("Add magnet"); err != nil {
		t.Fatalf("highlighted Add magnet is blocked: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Add torrent") {
		t.Fatalf("add dialog did not open from the highlighted control; texts: %v", tt.Texts())
	}
}

func TestDesktopSidebarFilterAndSearch(t *testing.T) {
	m := newTestManager(t)
	const otherHash = "fedcba9876543210fedcba9876543210fedcba98"
	if _, err := m.AddMagnet("magnet:?xt=urn:btih:"+desktopHash, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddMagnet("magnet:?xt=urn:btih:"+otherHash, ""); err != nil {
		t.Fatal(err)
	}
	rows := m.Snapshot()
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if err := m.Stop(desktopHash); err != nil {
		t.Fatal(err)
	}
	plat := &fakePlatform{}
	a := NewDesktop(m, "1.2.3", plat, &fakeUpdater{})
	tt := ui.NewTester(a.View(), 1120, 740)
	defer tt.Close()

	if err := tt.Click("Paused"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(rows[0].Name) || tt.HasText(rows[1].Name) {
		t.Fatalf("paused filter failed; texts: %v", tt.Texts())
	}
	if err := tt.Click("All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(rows[0].Name) || !tt.HasText(rows[1].Name) {
		t.Fatal("all filter did not restore both rows")
	}
	if err := tt.Focus("Search torrents"); err != nil {
		t.Fatal(err)
	}
	tt.Type(otherHash[:8])
	tt.Frame()
	if !tt.HasText(rows[1].Name) || tt.HasText(rows[0].Name) {
		t.Fatalf("search failed; texts: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("no-such-torrent")
	tt.Frame()
	if !tt.HasText("No torrents here") {
		t.Fatalf("search empty state missing; texts: %v", tt.Texts())
	}
}
