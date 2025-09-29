package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type LocalBackend struct {
	BaseDir string
}

func NewLocalBackend(baseDir string) *LocalBackend {
	return &LocalBackend{BaseDir: baseDir}
}

func (l *LocalBackend) pathForKey(key string) string {
	// Basic sanitization: clean the path and prevent absolute paths.
	clean := filepath.Clean(key)
	if filepath.IsAbs(clean) {
		clean = clean[1:]
	}
	return filepath.Join(l.BaseDir, clean)
}

// Put writes the contents of r to a temporary file and atomically moves it into place.
func (l *LocalBackend) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (UploadedFileInfo, error) {
	path := l.pathForKey(key)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return UploadedFileInfo{}, err
	}

	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return UploadedFileInfo{}, err
	}

	// Ensure the temp file is cleaned up on error.
	var writeErr error
	defer func() {
		f.Close()
		if writeErr != nil {
			_ = os.Remove(tmp)
		}
	}()

	// Copy data. We intentionally do not buffer the whole payload in memory.
	n, err := io.Copy(f, r)
	if err != nil {
		writeErr = err
		return UploadedFileInfo{}, err
	}

	// Sync to disk before rename
	if err := f.Sync(); err != nil {
		writeErr = err
		return UploadedFileInfo{}, err
	}

	if err := os.Rename(tmp, path); err != nil {
		writeErr = err
		return UploadedFileInfo{}, err
	}

	return UploadedFileInfo{Key: key, Size: n}, nil
}

// Get opens the file for reading and returns a ReadCloser and size. Caller must close.
func (l *LocalBackend) Get(ctx context.Context, key string) (io.ReadCloser, int64, string, error) {
	path := l.pathForKey(key)
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, "", err
	}
	return f, fi.Size(), "", nil
}

func (l *LocalBackend) Delete(ctx context.Context, key string) error {
	path := l.pathForKey(key)
	if err := os.Remove(path); err != nil {
		return err
	}
	return nil
}

func (l *LocalBackend) PresignDownload(ctx context.Context, key string, expiresSeconds int) (string, error) {
	return "", fmt.Errorf("presign not supported for local backend")
}
