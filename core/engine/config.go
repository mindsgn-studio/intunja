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
}

// Validate reports whether the config can be applied.
func (c Config) Validate() error {
	if c.IncomingPort < 1 || c.IncomingPort > 65535 {
		return fmt.Errorf("invalid incoming port (%d): must be between 1 and 65535", c.IncomingPort)
	}
	if c.DownloadDirectory == "" {
		return fmt.Errorf("download directory must not be empty")
	}
	return nil
}
