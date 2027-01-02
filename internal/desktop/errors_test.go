package desktop

import (
	"errors"
	"strings"
	"testing"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
	"github.com/mindsgn-studio/intunja/locales"
)

func TestErrorTextTranslatesCoreErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"duplicate", downloads.ErrDuplicate, locales.TorrentAlreadyInList()},
		{"queue full", downloads.ErrQueueFull, locales.DownloadLimitReached()},
		{"invalid source", downloads.ErrInvalid, locales.InvalidTorrentSource()},
		{"not found", downloads.ErrNotFound, locales.TorrentNotFound()},
		{"closed", downloads.ErrClosed, locales.DownloadsManagerClosed()},
		{"data dir locked", &downloads.Error{Code: downloads.CodeDataDirLocked}, locales.ErrorDataDirLocked()},
		{"empty dir", &settings.Error{Code: settings.CodeDownloadDirEmpty}, locales.SettingsDownloadDirEmpty()},
		{"bad theme", &settings.Error{Code: settings.CodeUnknownTheme, Detail: `"blue"`}, locales.SettingsUnknownTheme(`"blue"`)},
		{"save settings wraps settings error", &downloads.Error{
			Code: downloads.CodeSaveSettings,
			Err:  &settings.Error{Code: settings.CodeWrite, Err: errors.New("disk full")},
		}, locales.ErrorSaveSettings(locales.ErrorWriteSettings("disk full"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errorText(tc.err); got != tc.want {
				t.Fatalf("errorText(%v) = %q, want %q", tc.err, got, tc.want)
			}
			if got := errorText(translateError(tc.err)); got != tc.want {
				t.Fatalf("translated errorText = %q, want %q", got, tc.want)
			}
			if !strings.Contains(tc.want, " ") {
				t.Fatalf("expected a translated sentence, got %q", tc.want)
			}
		})
	}
	// translateError keeps the original error in the chain so errors.Is works.
	for _, sentinel := range []error{downloads.ErrDuplicate, downloads.ErrQueueFull, downloads.ErrInvalid, downloads.ErrNotFound} {
		if !errors.Is(translateError(sentinel), sentinel) {
			t.Fatalf("translateError lost sentinel %v in error chain", sentinel)
		}
	}
}

func TestInvalidSourceDetailErrorIsTypedAndTranslated(t *testing.T) {
	err := &downloads.Error{Code: downloads.CodeInvalidSourceDetail, Detail: "bad", Err: downloads.ErrInvalid}
	if !errors.Is(err, downloads.ErrInvalid) {
		t.Fatalf("detail error does not match ErrInvalid: %v", err)
	}
	if got, want := errorText(err), locales.InvalidTorrentSourceDetail("bad"); got != want {
		t.Fatalf("errorText = %q, want %q", got, want)
	}
}
