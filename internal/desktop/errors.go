package desktop

import (
	"errors"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
	"github.com/mindsgn-studio/intunja/locales"
)

// localizedError wraps a core error with a message in the app's language. It
// keeps the original error in the chain so errors.Is and errors.As still work.
type localizedError struct {
	err error
	msg string
}

func (e localizedError) Error() string { return e.msg }
func (e localizedError) Unwrap() error { return e.err }

// translateError returns err with its message translated for the UI.
func translateError(err error) error {
	if err == nil {
		return nil
	}
	return localizedError{err: err, msg: errorText(err)}
}

// errorText returns err's message in the app's language. Errors from the
// shared core packages carry a code that is mapped here; other errors keep
// their own message.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	var de *downloads.Error
	if errors.As(err, &de) {
		return downloadsErrorText(de)
	}
	var se *settings.Error
	if errors.As(err, &se) {
		return settingsErrorText(se)
	}
	return err.Error()
}

func downloadsErrorText(e *downloads.Error) string {
	switch e.Code {
	case downloads.CodeDuplicate:
		return locales.TorrentAlreadyInList()
	case downloads.CodeQueueFull:
		return locales.DownloadLimitReached()
	case downloads.CodeInvalidSource:
		return locales.InvalidTorrentSource()
	case downloads.CodeInvalidSourceDetail:
		return locales.InvalidTorrentSourceDetail(e.Detail)
	case downloads.CodeInvalidSourceNoInfoHash:
		return locales.InvalidTorrentSourceNoInfoHash()
	case downloads.CodeInvalidSourceNoFile:
		return locales.InvalidTorrentSourceNoFile()
	case downloads.CodeNotFound:
		return locales.TorrentNotFound()
	case downloads.CodeClosed:
		return locales.DownloadsManagerClosed()
	case downloads.CodeConfigRequired:
		return locales.ErrorDownloadsConfigRequired()
	case downloads.CodeCreateDownloadDirectory:
		return locales.ErrorCreateDownloadDirectory(causeText(e))
	case downloads.CodeCreateDataDirectory:
		return locales.ErrorCreateDataDirectory(causeText(e))
	case downloads.CodeDataDirLocked:
		return locales.ErrorDataDirLocked()
	case downloads.CodeOpenTorrentDatabase:
		return locales.ErrorOpenTorrentDatabase(causeText(e))
	case downloads.CodeConfigureTorrentEngine:
		return locales.ErrorConfigureTorrentEngine(causeText(e))
	case downloads.CodeSaveSettings:
		return locales.ErrorSaveSettings(causeText(e))
	case downloads.CodeAddMagnet:
		return locales.ErrorAddMagnet(causeText(e))
	case downloads.CodeAddTorrentFile:
		return locales.ErrorAddTorrentFile(causeText(e))
	default:
		return e.Error()
	}
}

func settingsErrorText(e *settings.Error) string {
	switch e.Code {
	case settings.CodeDownloadDirEmpty:
		return locales.SettingsDownloadDirEmpty()
	case settings.CodeDownloadDirInvalidChar:
		return locales.SettingsDownloadDirInvalidChar()
	case settings.CodeMaxConcurrentRange:
		return locales.SettingsMaxConcurrentRange()
	case settings.CodeRateLimitsNegative:
		return locales.SettingsRateLimitsNegative()
	case settings.CodeIncomingPortRange:
		return locales.SettingsIncomingPortRange()
	case settings.CodeUnknownTheme:
		return locales.SettingsUnknownTheme(e.Detail)
	case settings.CodeRead:
		return locales.ErrorReadSettings(causeText(e))
	case settings.CodeCreateDirectory:
		return locales.ErrorCreateSettingsDirectory(causeText(e))
	case settings.CodeWrite:
		return locales.ErrorWriteSettings(causeText(e))
	case settings.CodeSync:
		return locales.ErrorSyncSettings(causeText(e))
	case settings.CodeClose:
		return locales.ErrorCloseSettings(causeText(e))
	case settings.CodeReplace:
		return locales.ErrorReplaceSettings(causeText(e))
	default:
		return e.Error()
	}
}

// causeText returns the translated detail of a wrapped core error, or the
// underlying error's own message for errors outside the core packages.
func causeText(e interface{ Unwrap() error }) string {
	err := e.Unwrap()
	if err == nil {
		return ""
	}
	return errorText(err)
}
