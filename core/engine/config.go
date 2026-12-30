package engine

import "fmt"

type Config struct {
	AutoStart             bool   `json:"AutoStart"`
	DisableEncryption     bool   `json:"DisableEncryption"`
	DownloadDirectory     string `json:"DownloadDirectory"`
	EnableUpload          bool   `json:"EnableUpload"`
	EnableSeeding         bool   `json:"EnableSeeding"`
	IncomingPort          int    `json:"IncomingPort"`
	TorrentStoreDirectory string `json:"TorrentStoreDirectory"`
	// MaxDownloadRate and MaxUploadRate are in bytes per second; 0 is unlimited.
	MaxDownloadRate int64 `json:"MaxDownloadRate"`
	MaxUploadRate   int64 `json:"MaxUploadRate"`
	// Network isolation switches. They default to off; tests and embedded
	// users can turn them on to stay local.
	DisableDHT              bool `json:"DisableDHT,omitempty"`
	DisableTrackers         bool `json:"DisableTrackers,omitempty"`
	DisableUTP              bool `json:"DisableUTP,omitempty"`
	NoDefaultPortForwarding bool `json:"NoDefaultPortForwarding,omitempty"`
	LoopbackOnly            bool `json:"LoopbackOnly,omitempty"`
}

// Validate reports whether the config can be applied.
func (c Config) Validate() error {
	if c.IncomingPort < 1 || c.IncomingPort > 65535 {
		return fmt.Errorf("invalid incoming port (%d): must be between 1 and 65535", c.IncomingPort)
	}
	if c.DownloadDirectory == "" {
		return fmt.Errorf("download directory must not be empty")
	}
	if c.MaxDownloadRate < 0 || c.MaxUploadRate < 0 {
		return fmt.Errorf("rate limits must not be negative")
	}
	return nil
}
