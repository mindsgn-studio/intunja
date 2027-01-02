package engine

import (
	"time"

	"github.com/anacrolix/torrent"
)

type Torrent struct {
	InfoHash     string
	Name         string
	Loaded       bool
	Downloaded   int64
	Size         int64
	Files        []*File
	Started      bool
	Dropped      bool
	Percent      float32
	DownloadRate float32
	UploadRate   float32
	Peers        int
	Seeders      int
	Destination  string
	t            *torrent.Torrent
	updatedAt    time.Time
	lastUpload   int64
}

type File struct {
	//anacrolix/torrent
	Path      string
	Size      int64
	Chunks    int
	Completed int
	//cloud torrent
	Started bool
	Percent float32
	f       *torrent.File
}

func (torrent *Torrent) Update(t *torrent.Torrent) {
	torrent.Name = t.Name()
	torrent.Loaded = t.Info() != nil
	if torrent.Loaded {
		torrent.updateLoaded(t)
	}
	torrent.t = t
}

func (torrent *Torrent) updateLoaded(t *torrent.Torrent) {

	torrent.Size = t.Length()
	totalChunks := 0
	totalCompleted := 0
	var wantedSize, wantedCompleted int64

	tfiles := t.Files()
	if len(tfiles) > 0 && torrent.Files == nil {
		torrent.Files = make([]*File, len(tfiles))
	}
	//merge in files
	for i, f := range tfiles {
		path := f.Path()
		file := torrent.Files[i]
		if file == nil {
			// Files are wanted by default once metadata loads; StartTorrent
			// (DownloadAll) and StopFile (priority none) act on this flag.
			file = &File{Path: path, Started: true}
			torrent.Files[i] = file
		}
		chunks := f.State()

		file.Size = f.Length()
		file.Chunks = len(chunks)
		completed := 0
		for _, p := range chunks {
			if p.Complete {
				completed++
				if file.Started {
					wantedCompleted += p.Bytes
				}
			}
		}
		file.Completed = completed
		file.Percent = percent(int64(file.Completed), int64(file.Chunks))
		file.f = f

		totalChunks += file.Chunks
		totalCompleted += file.Completed
		if file.Started {
			wantedSize += file.Size
		}
	}

	// Percent covers only wanted (started) files, so a torrent with a stopped
	// file can still reach 100% when everything the user wants is complete.
	now := time.Now()
	bytes := t.BytesCompleted()
	if len(torrent.Files) > 0 && wantedSize > 0 {
		torrent.Percent = percent(wantedCompleted, wantedSize)
	} else {
		torrent.Percent = percent(bytes, torrent.Size)
	}
	stats := t.Stats()
	torrent.Peers = stats.ActivePeers + stats.HalfOpenPeers
	torrent.Seeders = stats.ConnectedSeeders
	uploaded := stats.BytesWrittenData.Int64()
	if !torrent.updatedAt.IsZero() {
		dt := float32(now.Sub(torrent.updatedAt))
		if dt > 0 {
			db := float32(bytes - torrent.Downloaded)
			rate := db * (float32(time.Second) / dt)
			if rate >= 0 {
				torrent.DownloadRate = rate
			}
			ub := float32(uploaded - torrent.lastUpload)
			urate := ub * (float32(time.Second) / dt)
			if urate >= 0 {
				torrent.UploadRate = urate
			}
		}
	}
	torrent.Downloaded = bytes
	torrent.lastUpload = uploaded
	torrent.updatedAt = now
}

func percent(n, total int64) float32 {
	if total == 0 {
		return float32(0)
	}
	return float32(int(float64(10000)*(float64(n)/float64(total)))) / 100
}
