package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/mindsgn-studio/intunja/core/engine"
)

type bridgeRequest struct {
	ID        string `json:"id,omitempty"`
	Command   string `json:"command"`
	MagnetURI string `json:"magnetUri,omitempty"`
	InfoHash  string `json:"infoHash,omitempty"`
}

type bridgeResponse struct {
	ID       string          `json:"id,omitempty"`
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Snapshot *bridgeSnapshot `json:"snapshot,omitempty"`
}

type bridgeSnapshot struct {
	Version  string          `json:"version"`
	Config   bridgeConfig    `json:"config"`
	Torrents []bridgeTorrent `json:"torrents"`
}

type bridgeConfig struct {
	AutoStart         bool   `json:"autoStart"`
	DisableEncryption bool   `json:"disableEncryption"`
	DownloadDirectory string `json:"downloadDirectory"`
	EnableUpload      bool   `json:"enableUpload"`
	EnableSeeding     bool   `json:"enableSeeding"`
	IncomingPort      int    `json:"incomingPort"`
}

type bridgeTorrent struct {
	InfoHash     string       `json:"infoHash"`
	Name         string       `json:"name"`
	Loaded       bool         `json:"loaded"`
	Downloaded   int64        `json:"downloaded"`
	Size         int64        `json:"size"`
	Started      bool         `json:"started"`
	Dropped      bool         `json:"dropped"`
	Percent      float32      `json:"percent"`
	DownloadRate float32      `json:"downloadRate"`
	Files        []bridgeFile `json:"files,omitempty"`
}

type bridgeFile struct {
	Path      string  `json:"path"`
	Size      int64   `json:"size"`
	Chunks    int     `json:"chunks"`
	Completed int     `json:"completed"`
	Started   bool    `json:"started"`
	Percent   float32 `json:"percent"`
}

func runBridge(configPath, version string) error {
	runtime, err := newLocalRuntime(configPath)
	if err != nil {
		return err
	}
	defer runtime.cleanup()

	writer := json.NewEncoder(os.Stdout)
	writer.SetEscapeHTML(false)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req bridgeRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if encodeErr := writer.Encode(bridgeResponse{
				OK:    false,
				Error: fmt.Sprintf("invalid request: %v", err),
			}); encodeErr != nil {
				return fmt.Errorf("write bridge response: %w", encodeErr)
			}
			continue
		}

		resp := handleBridgeRequest(runtime.engine, version, req)
		if err := writer.Encode(resp); err != nil {
			return fmt.Errorf("write bridge response: %w", err)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read bridge request: %w", err)
	}

	return nil
}

func handleBridgeRequest(e engine.EngineInterface, version string, req bridgeRequest) bridgeResponse {
	resp := bridgeResponse{
		ID: req.ID,
		OK: true,
	}

	var err error
	switch req.Command {
	case "", "snapshot":
	case "addMagnet":
		err = e.NewMagnet(req.MagnetURI)
	case "startTorrent":
		err = e.StartTorrent(req.InfoHash)
	case "stopTorrent":
		err = e.StopTorrent(req.InfoHash)
	case "deleteTorrent":
		err = e.DeleteTorrent(req.InfoHash)
	default:
		err = fmt.Errorf("unknown command: %s", req.Command)
	}

	if err != nil {
		resp.OK = false
		resp.Error = err.Error()
	}

	resp.Snapshot = &bridgeSnapshot{
		Version:  version,
		Config:   bridgeConfigFrom(e.Config()),
		Torrents: bridgeTorrents(e.GetTorrents()),
	}

	return resp
}

func bridgeTorrents(ts map[string]*engine.Torrent) []bridgeTorrent {
	if len(ts) == 0 {
		return []bridgeTorrent{}
	}

	keys := make([]string, 0, len(ts))
	for key := range ts {
		keys = append(keys, key)
	}

	sort.Slice(keys, func(i, j int) bool {
		a := ts[keys[i]]
		b := ts[keys[j]]
		if a == nil && b == nil {
			return keys[i] < keys[j]
		}
		if a == nil {
			return false
		}
		if b == nil {
			return true
		}

		nameA := strings.ToLower(a.Name)
		nameB := strings.ToLower(b.Name)
		if nameA == nameB {
			return a.InfoHash < b.InfoHash
		}
		return nameA < nameB
	})

	result := make([]bridgeTorrent, 0, len(keys))
	for _, key := range keys {
		torrent := ts[key]
		if torrent == nil {
			continue
		}

		files := make([]bridgeFile, 0, len(torrent.Files))
		for _, file := range torrent.Files {
			if file == nil {
				continue
			}
			files = append(files, bridgeFile{
				Path:      file.Path,
				Size:      file.Size,
				Chunks:    file.Chunks,
				Completed: file.Completed,
				Started:   file.Started,
				Percent:   file.Percent,
			})
		}

		result = append(result, bridgeTorrent{
			InfoHash:     torrent.InfoHash,
			Name:         torrent.Name,
			Loaded:       torrent.Loaded,
			Downloaded:   torrent.Downloaded,
			Size:         torrent.Size,
			Started:      torrent.Started,
			Dropped:      torrent.Dropped,
			Percent:      torrent.Percent,
			DownloadRate: torrent.DownloadRate,
			Files:        files,
		})
	}

	return result
}

func bridgeConfigFrom(cfg engine.Config) bridgeConfig {
	return bridgeConfig{
		AutoStart:         cfg.AutoStart,
		DisableEncryption: cfg.DisableEncryption,
		DownloadDirectory: cfg.DownloadDirectory,
		EnableUpload:      cfg.EnableUpload,
		EnableSeeding:     cfg.EnableSeeding,
		IncomingPort:      cfg.IncomingPort,
	}
}
