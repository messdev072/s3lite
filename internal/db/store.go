package db

import "time"

type ObjectMeta struct {
	Key         string
	Size        int64
	ContentType string
	SHA256      string
	CreatedAt   time.Time
}

type MetadataStore interface {
	Create(meta ObjectMeta) error
	Get(key string) (ObjectMeta, error)
	Delete(key string) error
}
