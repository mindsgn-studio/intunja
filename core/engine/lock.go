package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// DirLock is an exclusive lock on a data directory. It stops two Intunja
// processes from using the same settings, database and torrent files at once.
type DirLock struct {
	file *os.File
	path string
}

// ErrDataDirLocked means another process already holds the data directory.
var ErrDataDirLocked = errors.New("data directory is already in use")

// AcquireDirLock takes an exclusive, non-blocking lock on dir. The directory
// is created when missing. Release it with Release.
func AcquireDirLock(dir string) (*DirLock, error) {
	if dir == "" {
		return nil, errors.New("data directory is empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, ".intunja.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if lockUnavailable(err) {
			return nil, fmt.Errorf("%w: %s", ErrDataDirLocked, dir)
		}
		return nil, err
	}
	return &DirLock{file: f, path: path}, nil
}

// Release drops the lock and closes the lock file. The lock file stays on
// disk so a later process can lock the same inode without a race.
func (l *DirLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	unlockErr := unlockFile(f)
	closeErr := f.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
