package storage

import "time"

type MultipartPart struct {
	PartNumber int
	Size       int64
	SHA256     string
	Path       string
}

type MultipartUpload struct {
	UploadID   string
	Key        string
	CreatedAt  time.Time
	Parts      map[int]*MultipartPart
	UploadPath string
}

type MultipartStore interface {
	CreateMultipart(uploadID, key string) (*MultipartUpload, error)
	AddMultipartPart(uploadID string, part *MultipartPart) error
	ListMultipartParts(uploadID string) ([]*MultipartPart, error)
	CompleteMultipart(uploadID string) (*MultipartUpload, error)
	AbortMultipart(uploadID string) error
}
