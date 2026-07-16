package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mindsgn-studio/intunja/core/engine"
)

type runtimeHandle struct {
	engine  engine.EngineInterface
	cleanup func()
}

func defaultConfig() engine.Config {
	return engine.Config{
		AutoStart:         true,
		DisableEncryption: false,
		DownloadDirectory: "./downloads",
		EnableUpload:      true,
		EnableSeeding:     true,
		IncomingPort:      50007,
	}
}

func loadConfig(configPath string) (engine.Config, error) {
	cfg := defaultConfig()
	if configPath == "" {
		return cfg, nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config: %w", err)
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("decode config: %w", err)
	}

	if cfg.DownloadDirectory == "" {
		cfg.DownloadDirectory = defaultConfig().DownloadDirectory
	}
	if cfg.IncomingPort == 0 {
		cfg.IncomingPort = defaultConfig().IncomingPort
	}
	if override := strings.TrimSpace(os.Getenv("INTUNJA_INCOMING_PORT")); override != "" {
		port, err := strconv.Atoi(override)
		if err != nil {
			return cfg, fmt.Errorf("invalid INTUNJA_INCOMING_PORT: %w", err)
		}
		cfg.IncomingPort = port
	}

	return cfg, nil
}

func newLocalRuntime(configPath string) (*runtimeHandle, error) {
	cfg, err := loadConfig(configPath)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(cfg.DownloadDirectory, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create download directory: %w", err)
	}

	e := engine.New()
	cleanup := func() {}

	dbPath := filepath.Join(cfg.DownloadDirectory, "intunja.db")
	if p, err := engine.NewPersister(dbPath); err == nil {
		e.AttachPersister(p)
		cleanup = func() {
			e.DetachPersister()
			p.Close()
		}
	} else {
		fmt.Fprintf(os.Stderr, "warning: could not open persister: %v\n", err)
	}

	if err := e.Configure(cfg); err != nil {
		if cfg.IncomingPort != 0 && strings.Contains(err.Error(), "address already in use") {
			fallback := cfg
			fallback.IncomingPort = 0
			if fallbackErr := e.Configure(fallback); fallbackErr == nil {
				fmt.Fprintf(os.Stderr, "warning: incoming port %d is busy, using an ephemeral port instead\n", cfg.IncomingPort)
				cfg = fallback
				err = nil
			}
		}
	}

	if err != nil {
		cleanup()
		return nil, fmt.Errorf("failed to configure engine: %w", err)
	}

	e.RehydrateFromPersister()

	return &runtimeHandle{
		engine:  e,
		cleanup: cleanup,
	}, nil
}
