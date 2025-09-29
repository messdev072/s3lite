package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"s3lite/internal/db"
	"s3lite/internal/storage"
	"strconv"
	"time"
)

type Server struct {
	Store   db.MetadataStore
	Backend storage.StorageBackend
	Secret  []byte
}

func NewServer(store db.MetadataStore, backend storage.StorageBackend, secret []byte) *Server {
	return &Server{
		Store:   store,
		Backend: backend,
		Secret:  secret,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/upload", s.handleUpload)
	mux.HandleFunc("/objects/", s.handleDownload)
	mux.HandleFunc("/meta/", s.handleMetadata)
	mux.HandleFunc("/presign/", s.handlePresign)
	return mux
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		key = fmt.Sprintf("%d.bin", time.Now().UnixNano())
	}
	key = filepath.Clean(key)

	hasher := sha256.New()
	tee := io.TeeReader(r.Body, hasher)

	info, err := s.Backend.Put(r.Context(), key, tee, r.ContentLength, r.Header.Get("Content-Type"))
	if err != nil {
		http.Error(w, "failed to store object: "+err.Error(), http.StatusInternalServerError)
		return
	}

	sum := fmt.Sprintf("%x", hasher.Sum(nil))

	meta := db.ObjectMeta{
		Key:         info.Key,
		Size:        info.Size,
		ContentType: r.Header.Get("Content-Type"),
		SHA256:      sum,
		CreatedAt:   time.Now(),
	}
	if err := s.Store.Create(meta); err != nil {
		http.Error(w, "failed to store metadata: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(meta)
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	key := filepath.Base(r.URL.Path)
	rc, size, ctype, err := s.Backend.Get(r.Context(), key)
	if err != nil {
		http.Error(w, "failed to get object: "+err.Error(), http.StatusNotFound)
		return
	}
	defer rc.Close()

	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleMetadata(w http.ResponseWriter, r *http.Request) {
	key := filepath.Base(r.URL.Path)
	meta, err := s.Store.Get(key)
	if err != nil {
		http.Error(w, "failed to get metadata: "+err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meta)
}

func (s *Server) handlePresign(w http.ResponseWriter, r *http.Request) {
	key := filepath.Base(r.URL.Path)
	expires := time.Now().Add(5 * time.Minute).Unix()
	data := fmt.Sprintf("%s:%d", key, expires)

	mac := hmac.New(sha256.New, s.Secret)
	mac.Write([]byte(data))
	signature := base64.URLEncoding.EncodeToString(mac.Sum(nil))

	url := fmt.Sprintf("/objects/%s?exp=%d&sig=%s", key, expires, signature)
	w.Write([]byte(url))
}
