package desktop

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
	"github.com/mindsgn-studio/intunja/locales"
)

// Platform isolates the OS-facing actions used by the UI and app shell so
// UI tests can run without a real desktop.
type Platform interface {
	Notify(id, title, body string) error
	SetStartAtLogin(on bool) error
	OpenPath(path string) error
	Reveal(path string) error
	OpenURL(url string) error
	CopyText(text string)
	PickDirectory() (string, error)
	PickTorrentFile() (string, error)
	ConfirmRemove(name string) (ok, deleteFiles bool, err error)
	Relaunch()
}

type nativePlatform struct {
	window func() *mygo.Window
}

func (p nativePlatform) Notify(id, title, body string) error {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	return n.Show()
}

func (p nativePlatform) SetStartAtLogin(on bool) error { return mygo.App.SetOpenAtLogin(on) }

func (p nativePlatform) OpenPath(path string) error { return mygo.Shell.OpenPath(path) }

func (p nativePlatform) Reveal(path string) error { return mygo.Shell.RevealItem(path) }

func (p nativePlatform) OpenURL(url string) error { return mygo.Shell.OpenExternal(url) }

func (p nativePlatform) CopyText(text string) { mygo.Clipboard.WriteText(text) }

func (p nativePlatform) PickDirectory() (string, error) {
	var parent *mygo.Window
	if p.window != nil {
		parent = p.window()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    parent,
		Title:     locales.ChooseDownloadFolderTitle(),
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (p nativePlatform) PickTorrentFile() (string, error) {
	var parent *mygo.Window
	if p.window != nil {
		parent = p.window()
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  parent,
		Title:   locales.ChooseTorrentFileTitle(),
		Filters: []mygo.FileFilter{{Name: locales.BitTorrentFilesFilter(), Extensions: []string{"torrent"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (p nativePlatform) ConfirmRemove(name string) (bool, bool, error) {
	var parent *mygo.Window
	if p.window != nil {
		parent = p.window()
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:             parent,
		Type:               mygo.MessageWarning,
		Title:              locales.RemoveTorrentDialogTitle(),
		Message:            locales.RemoveTorrentDialogMessage(name),
		Detail:             locales.RemoveTorrentDialogDetail(),
		Buttons:            []string{locales.Cancel(), locales.Remove()},
		DefaultButton:      0,
		CancelButton:       0,
		DestructiveButtons: []int{1},
		CheckboxLabel:      locales.RemoveTorrentDialogCheckbox(),
	})
	if err != nil {
		return false, false, err
	}
	return res.Button == 1, res.CheckboxChecked, nil
}

func (p nativePlatform) Relaunch() { mygo.App.Relaunch() }

// UpdateInfo is the subset of mygo.Update shown to the user.
type UpdateInfo struct {
	Version string
	Notes   string
}

// UpdateService wraps MyGo's updater so the UI can be tested with a fake.
type UpdateService interface {
	Enabled() bool
	Check(ctx context.Context) (*UpdateInfo, error)
	Install(ctx context.Context, progress func(downloaded, total int64)) error
	Relaunch()
}

// nativeUpdates keeps the latest found update for Install.
type nativeUpdates struct {
	found *mygo.Update
}

func (u *nativeUpdates) Enabled() bool { return mygo.Updater.Enabled() }

func (u *nativeUpdates) Check(ctx context.Context) (*UpdateInfo, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	if up == nil {
		u.found = nil
		return nil, nil
	}
	u.found = up
	return &UpdateInfo{Version: up.Version, Notes: up.Notes}, nil
}

func (u *nativeUpdates) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	if u.found == nil {
		return errors.New(locales.ErrorNoUpdateAvailable())
	}
	return u.found.Install(ctx, progress)
}

func (u *nativeUpdates) Relaunch() { mygo.App.Relaunch() }
