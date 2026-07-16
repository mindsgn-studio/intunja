package engine

import (
	"strings"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
)

func TestSanitizeMagnetPreservesAuxiliaryParamsAndDropsInvalidTrackers(t *testing.T) {
	input := " magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&dn=ubuntu.iso&tr=udp://tracker.example:80/announce&tr=wss://tracker.invalid/socket&x.pe=1.2.3.4:6881&ws=https://example.com/file.iso "

	sanitized, dropped, err := SanitizeMagnet(input)
	if err != nil {
		t.Fatalf("SanitizeMagnet returned error: %v", err)
	}

	if len(dropped) != 1 || dropped[0] != "wss://tracker.invalid/socket" {
		t.Fatalf("unexpected dropped trackers: %#v", dropped)
	}

	parsed, err := metainfo.ParseMagnetUri(sanitized)
	if err != nil {
		t.Fatalf("sanitized magnet should still parse: %v", err)
	}

	if parsed.DisplayName != "ubuntu.iso" {
		t.Fatalf("expected display name to survive sanitization, got %q", parsed.DisplayName)
	}

	if got := parsed.Params.Get("x.pe"); got != "1.2.3.4:6881" {
		t.Fatalf("expected x.pe param to survive sanitization, got %q", got)
	}

	if got := parsed.Params.Get("ws"); got != "https://example.com/file.iso" {
		t.Fatalf("expected ws param to survive sanitization, got %q", got)
	}

	if len(parsed.Trackers) != 1 || parsed.Trackers[0] != "udp://tracker.example:80/announce" {
		t.Fatalf("unexpected sanitized trackers: %#v", parsed.Trackers)
	}
}

func TestSanitizeMagnetRejectsMissingInfoHash(t *testing.T) {
	_, _, err := SanitizeMagnet("magnet:?dn=missing")
	if err == nil {
		t.Fatal("expected error for missing info hash")
	}

	if !strings.Contains(err.Error(), "missing v1 infohash") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRecoverAsErrorConvertsPanics(t *testing.T) {
	err := recoverAsError("test-op", func() error {
		panic("boom")
	})
	if err == nil {
		t.Fatal("expected panic to be converted into an error")
	}

	if !strings.Contains(err.Error(), "panic in test-op: boom") {
		t.Fatalf("unexpected error: %v", err)
	}
}
