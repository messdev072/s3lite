package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type FSStore struct {
	mu      sync.Mutex
	uploads map[string]*MultipartUpload
	baseDir string
}

func NewFSStore(baseDir string) *FSStore {
	return &FSStore{
		uploads: make(map[string]*MultipartUpload),
		baseDir: baseDir,
	}
}

func (s *FSStore) CreateMultipart(uploadID, key string) (*MultipartUpload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	uploadPath := filepath.Join(s.baseDir, "multipart", uploadID)
	if err := os.MkdirAll(uploadPath, 0o755); err != nil {
		return nil, err
	}

	upload := &MultipartUpload{
		UploadID:   uploadID,
		Key:        key,
		CreatedAt:  time.Now(),
		Parts:      make(map[int]*MultipartPart),
		UploadPath: uploadPath,
	}
	s.uploads[uploadID] = upload
	return upload, nil
}

func (s *FSStore) AddMultipartPart(uploadID string, part *MultipartPart) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	upload, ok := s.uploads[uploadID]
	if !ok {
		return fmt.Errorf("upload ID %s not found", uploadID)
	}
	upload.Parts[part.PartNumber] = part
	return nil
}

func (s *FSStore) ListMultipartParts(uploadID string) ([]*MultipartPart, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	upload, ok := s.uploads[uploadID]
	if !ok {
		return nil, fmt.Errorf("upload ID %s not found", uploadID)
	}

	parts := make([]*MultipartPart, 0, len(upload.Parts))
	for _, part := range upload.Parts {
		parts = append(parts, part)
	}
	return parts, nil
}

func (s *FSStore) CompleteMultipart(uploadID string) (*MultipartUpload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	upload, ok := s.uploads[uploadID]
	if !ok {
		return nil, fmt.Errorf("upload ID %s not found", uploadID)
	}

	delete(s.uploads, uploadID)
	return upload, nil
}

func (s *FSStore) AbortMultipart(uploadID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	upload, ok := s.uploads[uploadID]
	if !ok {
		return fmt.Errorf("upload ID %s not found", uploadID)
	}

	if err := os.RemoveAll(upload.UploadPath); err != nil {
		return err
	}

	delete(s.uploads, uploadID)
	return nil
}
