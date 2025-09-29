package db

import (
	"errors"
	"sync"
	"time"
)

type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]ObjectMeta
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		items: make(map[string]ObjectMeta),
	}
}

func (s *MemoryStore) Create(meta ObjectMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	meta.CreatedAt = time.Now()
	s.items[meta.Key] = meta
	return nil
}

func (s *MemoryStore) Get(key string) (ObjectMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	meta, ok := s.items[key]
	if !ok {
		return ObjectMeta{}, errors.New("not found")
	}
	return meta, nil
}

func (s *MemoryStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[key]; !ok {
		return errors.New("not found")
	}
	delete(s.items, key)
	return nil
}
