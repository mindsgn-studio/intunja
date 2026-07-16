package engine

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
)

var supportedTrackerSchemes = map[string]struct{}{
	"http":  {},
	"https": {},
	"udp":   {},
}

type sanitizedMagnet struct {
	URI             string
	DroppedTrackers []string
}

func sanitizeMagnet(magnetURI string) (sanitizedMagnet, error) {
	trimmed := strings.TrimSpace(magnetURI)
	if trimmed == "" {
		return sanitizedMagnet{}, errors.New("empty magnet URI")
	}

	magnet, err := metainfo.ParseMagnetUri(trimmed)
	if err != nil {
		return sanitizedMagnet{}, fmt.Errorf("invalid magnet URI: %w", err)
	}

	goodTrackers := make([]string, 0, len(magnet.Trackers))
	droppedTrackers := make([]string, 0)
	for _, tracker := range magnet.Trackers {
		trackerURL, err := url.Parse(tracker)
		if err != nil || trackerURL.Scheme == "" {
			droppedTrackers = append(droppedTrackers, tracker)
			continue
		}

		if _, ok := supportedTrackerSchemes[strings.ToLower(trackerURL.Scheme)]; ok {
			goodTrackers = append(goodTrackers, tracker)
			continue
		}

		droppedTrackers = append(droppedTrackers, tracker)
	}

	magnet.Trackers = goodTrackers
	return sanitizedMagnet{
		URI:             magnet.String(),
		DroppedTrackers: droppedTrackers,
	}, nil
}

func recoverAsError(action string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in %s: %v", action, r)
		}
	}()

	return fn()
}

// SanitizeMagnet is an exported wrapper that returns the sanitized magnet URI
// along with a list of dropped trackers (for user-facing warnings).
func SanitizeMagnet(m string) (string, []string, error) {
	sanitized, err := sanitizeMagnet(m)
	if err != nil {
		return "", nil, err
	}

	return sanitized.URI, sanitized.DroppedTrackers, nil
}
