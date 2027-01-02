package cmd

import (
	"errors"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
)

// errorText returns a short user-facing message for err. Core packages return
// typed errors whose Code is translated here, so the TUI does not depend on
// the desktop locale catalog.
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
		return "Torrent is already in the list."
	case downloads.CodeQueueFull:
		return "Download limit reached. Pause or remove a torrent first."
	case downloads.CodeInvalidSource:
		return "Invalid magnet link or torrent file."
	case downloads.CodeInvalidSourceDetail:
		return "Invalid magnet link or torrent file: " + e.Detail
	case downloads.CodeInvalidSourceNoInfoHash:
		return "Magnet link has no info hash."
	case downloads.CodeInvalidSourceNoFile:
		return "No torrent file path was given."
	case downloads.CodeNotFound:
		return "Torrent not found."
	case downloads.CodeClosed:
		return "Downloads manager is closed."
	case downloads.CodeConfigRequired:
		return "Downloads configuration is incomplete."
	case downloads.CodeCreateDownloadDirectory:
		return "Could not create the download directory: " + causeText(e)
	case downloads.CodeCreateDataDirectory:
		return "Could not create the data directory: " + causeText(e)
	case downloads.CodeDataDirLocked:
		return "Another Intunja instance is already using this data directory."
	case downloads.CodeOpenTorrentDatabase:
		return "Could not open the torrent database: " + causeText(e)
	case downloads.CodeConfigureTorrentEngine:
		return "Could not configure the torrent engine: " + causeText(e)
	case downloads.CodeSaveSettings:
		return "Could not save settings: " + causeText(e)
	case downloads.CodeAddMagnet:
		return "Could not add the magnet link: " + causeText(e)
	case downloads.CodeAddTorrentFile:
		return "Could not add the torrent file: " + causeText(e)
	default:
		return e.Error()
	}
}

func settingsErrorText(e *settings.Error) string {
	switch e.Code {
	case settings.CodeDownloadDirEmpty:
		return "Download directory must not be empty."
	case settings.CodeDownloadDirInvalidChar:
		return "Download directory contains an invalid character."
	case settings.CodeMaxConcurrentRange:
		return "Concurrent downloads must be between 1 and 50."
	case settings.CodeRateLimitsNegative:
		return "Rate limits must not be negative."
	case settings.CodeIncomingPortRange:
		return "Incoming port must be between 1 and 65535."
	case settings.CodeUnknownTheme:
		return "Unknown theme: " + e.Detail
	case settings.CodeRead:
		return "Could not read settings: " + causeText(e)
	case settings.CodeCreateDirectory:
		return "Could not create the settings directory: " + causeText(e)
	case settings.CodeWrite:
		return "Could not write settings: " + causeText(e)
	case settings.CodeSync:
		return "Could not sync settings: " + causeText(e)
	case settings.CodeClose:
		return "Could not close settings: " + causeText(e)
	case settings.CodeReplace:
		return "Could not replace settings: " + causeText(e)
	default:
		return e.Error()
	}
}

func causeText(e interface{ Unwrap() error }) string {
	err := e.Unwrap()
	if err == nil {
		return ""
	}
	return errorText(err)
}
