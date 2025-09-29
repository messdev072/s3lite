package db

import (
	"database/sql"
	"errors"
	"time"
)

type PostgresStore struct {
	db *sql.DB
}

func NewPostgresStore(dns string) (*PostgresStore, error) {
	db, err := sql.Open("postgres", dns)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return &PostgresStore{db: db}, nil
}

func (p *PostgresStore) Create(meta ObjectMeta) error {
	_, err := p.db.Exec(`
		INSERT INTO objects (key, size, content_type, sha256, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (key) DO UPDATE 
		SET size = $2, content_type = $3, sha256 = $4, created_at = $5
	`, meta.Key, meta.Size, meta.ContentType, meta.SHA256, time.Now())
	return err
}

func (p *PostgresStore) Get(key string) (ObjectMeta, error) {
	var meta ObjectMeta
	err := p.db.QueryRow(`
		SELECT key, size, content_type, sha256, created_at
		FROM objects
		WHERE key = $1
	`, key).Scan(&meta.Key, &meta.Size, &meta.ContentType, &meta.SHA256, &meta.CreatedAt)
	if err == sql.ErrNoRows {
		return ObjectMeta{}, errors.New("not found")
	}
	return meta, err
}

func (p *PostgresStore) Delete(key string) error {
	_, err := p.db.Exec(`DELETE FROM objects WHERE key = $1`, key)
	return err
}
