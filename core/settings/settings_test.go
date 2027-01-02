package settings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateReturnsTypedErrors(t *testing.T) {
	base := Defaults(t.TempDir())
	cases := []struct {
		name string
		mod  func(*Settings)
		code ErrorCode
	}{
		{"empty dir", func(s *Settings) { s.DownloadDir = " " }, CodeDownloadDirEmpty},
		{"nul dir", func(s *Settings) { s.DownloadDir = "a\x00b" }, CodeDownloadDirInvalidChar},
		{"zero conc", func(s *Settings) { s.MaxConcurrent = 0 }, CodeMaxConcurrentRange},
		{"negative", func(s *Settings) { s.MaxUploadRateKBps = -1 }, CodeRateLimitsNegative},
		{"bad port", func(s *Settings) { s.IncomingPort = 70000 }, CodeIncomingPortRange},
		{"bad theme", func(s *Settings) { s.Theme = "blue" }, CodeUnknownTheme},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := base
			tc.mod(&s)
			var e *Error
			if !errors.As(s.Validate(), &e) {
				t.Fatalf("Validate() error is not *Error")
			}
			if e.Code != tc.code {
				t.Fatalf("error code = %q, want %q", e.Code, tc.code)
			}
			if tc.code == CodeUnknownTheme && e.Detail != `"blue"` {
				t.Fatalf("theme detail = %q, want quoted theme", e.Detail)
			}
		})
	}
}

func TestLoadDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	st, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got := st.Get()
	if got.MaxConcurrent != 3 || got.Theme != ThemeSystem || got.IncomingPort != 50007 || !got.CloseToTray {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if got.TourSeen {
		t.Fatalf("new settings should show the tour: %+v", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file not created: %v", err)
	}
	next := got
	next.DownloadDir = filepath.Join(dir, "dl")
	next.MaxConcurrent = 5
	next.MaxDownloadRateKBps = 512
	next.Theme = ThemeDark
	next.Notifications = false
	next.TourSeen = true
	if err := st.Set(next); err != nil {
		t.Fatal(err)
	}
	st2, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got2 := st2.Get()
	if got2.DownloadDir != next.DownloadDir || got2.MaxConcurrent != 5 || got2.MaxDownloadRateKBps != 512 || got2.Theme != ThemeDark || got2.Notifications || !got2.TourSeen {
		t.Fatalf("round trip mismatch: %+v", got2)
	}
}

func TestLoadPartialUsesDefaultsAndRecoversCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"downloadDir":"/tmp/custom"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got := st.Get()
	if got.DownloadDir != "/tmp/custom" || got.MaxConcurrent != 3 || !got.CloseToTray {
		t.Fatalf("partial load lost defaults: %+v", got)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Get().MaxConcurrent != 3 {
		t.Fatalf("corrupt file not recovered: %+v", st.Get())
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt copy missing: %v", err)
	}
}

func TestValidateRejectsInvalid(t *testing.T) {
	base := Defaults(t.TempDir())
	for name, mod := range map[string]func(*Settings){
		"empty dir": func(s *Settings) { s.DownloadDir = " " },
		"zero conc": func(s *Settings) { s.MaxConcurrent = 0 },
		"huge conc": func(s *Settings) { s.MaxConcurrent = 99 },
		"negative":  func(s *Settings) { s.MaxDownloadRateKBps = -1 },
		"bad port":  func(s *Settings) { s.IncomingPort = 0 },
		"bad theme": func(s *Settings) { s.Theme = "blue" },
	} {
		s := base
		mod(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want error", name)
		}
	}
	// Set must not modify stored settings when validation fails.
	st, err := Load(filepath.Join(t.TempDir(), "settings.json"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	before := st.Get()
	bad := before
	bad.MaxConcurrent = 0
	if err := st.Set(bad); err == nil {
		t.Fatal("Set accepted invalid settings")
	}
	if got := st.Get(); got.MaxConcurrent != before.MaxConcurrent {
		t.Fatalf("Set changed settings on failure: %+v", got)
	}
}
