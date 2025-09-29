package storage

import (
	"context"
	"io"
)

// UploadedFileInfo describes the stored object returned by Put
type UploadedFileInfo struct {
	Key  string
	Size int64
}

// StorageBackend is the abstraction our server code will depend on.
// We keep it intentionally small for Phase A.
type StorageBackend interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (UploadedFileInfo, error)
	Get(ctx context.Context, key string) (io.ReadCloser, int64, string, error)
	Delete(ctx context.Context, key string) error
	PresignDownload(ctx context.Context, key string, expires int) (string, error)
}
