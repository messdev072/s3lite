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

func (p *PostgresStore) CreateMultipart(uploadID, key string) (*MultipartUpload, error) {
	_, err := p.db.Exec(`
		INSERT INTO multipart_uploads (upload_id, key, created_at)
		VALUES ($1, $2, $3)
	`, uploadID, key, time.Now())
	if err != nil {
		return nil, err
	}
	return &MultipartUpload{
		UploadID:  uploadID,
		Key:       key,
		CreatedAt: time.Now(),
		Parts:     make(map[int]*MultipartPart),
	}, nil
}

func (p *PostgresStore) AddMultipartPart(uploadID string, part *MultipartPart) error {
	_, err := p.db.Exec(`
		INSERT INTO multipart_parts (upload_id, part_number, size, sha256, path)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (upload_id, part_number) DO UPDATE
		SET size = $3, sha256 = $4, path = $5
	`, uploadID, part.PartNumber, part.Size, part.SHA256, part.Path)
	return err
}

func (p *PostgresStore) ListMultipartParts(uploadID string) ([]*MultipartPart, error) {
	rows, err := p.db.Query(`
		SELECT part_number, size, sha256, path
		FROM multipart_parts
		WHERE upload_id = $1
		ORDER BY part_number
	`, uploadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var parts []*MultipartPart
	for rows.Next() {
		var part MultipartPart
		if err := rows.Scan(&part.PartNumber, &part.Size, &part.SHA256, &part.Path); err != nil {
			return nil, err
		}
		parts = append(parts, &part)
	}
	return parts, rows.Err()
}

func (p *PostgresStore) CompleteMultipart(uploadID string) (*MultipartUpload, error) {
	_, err := p.db.Exec(
		`UPDATE multipart_uploads SET completed=TRUE WHERE upload_id=$1`, uploadID,
	)
	if err != nil {
		return nil, err
	}

	//fetch metadata
	row := p.db.QueryRow(
		`SELECT upload_id, key, created_at FROM multipart_uploads WHERE upload_id=$1`, uploadID,
	)
	up := &MultipartUpload{UploadID: uploadID, Parts: make(map[int]*MultipartPart)}
	if err := row.Scan(&up.Key, &up.CreatedAt); err != nil {
		return nil, err
	}

	parts, err := p.ListMultipartParts(uploadID)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		up.Parts[part.PartNumber] = part
	}
	return up, nil
}

func (p *PostgresStore) AbortMultipart(uploadID string) error {
	_, err := p.db.Exec(`DELETE FROM multipart_parts WHERE upload_id = $1`, uploadID)
	if err != nil {
		return err
	}
	_, err = p.db.Exec(`DELETE FROM multipart_uploads WHERE upload_id = $1`, uploadID)
	return err
}
