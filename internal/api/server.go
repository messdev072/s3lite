package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"s3lite/internal/db"
	"s3lite/internal/storage"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Server struct {
	Store          db.MetadataStore
	Backend        storage.StorageBackend
	Secret         []byte
	MultipartStore storage.MultipartStore
}

func NewServer(store db.MetadataStore, backend storage.StorageBackend, secret []byte, multipartStore storage.MultipartStore) *Server {
	return &Server{
		Store:          store,
		Backend:        backend,
		Secret:         secret,
		MultipartStore: multipartStore,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// Legacy endpoints (keeping for backward compatibility)
	mux.HandleFunc("/upload", s.handleUpload)
	mux.HandleFunc("/meta/", s.handleMetadata)
	mux.HandleFunc("/presign/", s.handlePresign)

	// REST API endpoints
	mux.HandleFunc("/objects", s.handleObjects)
	mux.HandleFunc("/objects/", s.handleObjectsWithPath)

	// Multipart upload endpoints
	mux.HandleFunc("/multipart/start", s.handleMultipartStart)
	mux.HandleFunc("/multipart/", func(w http.ResponseWriter, r *http.Request) {
		// Route between part upload and complete based on path structure
		path := strings.TrimPrefix(r.URL.Path, "/multipart/")
		parts := strings.Split(path, "/")
		
		if len(parts) == 1 && r.Method == http.MethodPost {
			// POST /multipart/{uploadID} - complete multipart upload
			s.handleMultipartComplete(w, r)
		} else if len(parts) == 2 && r.Method == http.MethodPut {
			// PUT /multipart/{uploadID}/{partNumber} - upload part
			s.handleMultipartPart(w, r)
		} else {
			http.Error(w, "Invalid multipart endpoint", http.StatusBadRequest)
		}
	})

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

// handleObjects handles POST /objects for streaming upload
func (s *Server) handleObjects(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get object key from query parameter or generate one
	key := r.URL.Query().Get("key")
	if key == "" {
		key = fmt.Sprintf("%d.bin", time.Now().UnixNano())
	}
	key = filepath.Clean(key)

	// Create SHA256 hasher for integrity checking
	hasher := sha256.New()
	tee := io.TeeReader(r.Body, hasher)

	// Store the object in backend storage
	info, err := s.Backend.Put(r.Context(), key, tee, r.ContentLength, r.Header.Get("Content-Type"))
	if err != nil {
		http.Error(w, "Failed to store object: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Compute SHA256 hash
	sum := fmt.Sprintf("%x", hasher.Sum(nil))

	// Store metadata
	meta := db.ObjectMeta{
		Key:         info.Key,
		Size:        info.Size,
		ContentType: r.Header.Get("Content-Type"),
		SHA256:      sum,
		CreatedAt:   time.Now(),
	}

	if err := s.Store.Create(meta); err != nil {
		http.Error(w, "Failed to store metadata: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Return created object metadata
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(meta)
}

// handleObjectsWithPath handles /objects/:id and /objects/:id/presign routes
func (s *Server) handleObjectsWithPath(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// Parse the path to determine if it's a presign request
	// Path format: /objects/:id or /objects/:id/presign
	pathParts := splitPath(path)

	if len(pathParts) < 2 {
		http.Error(w, "Object ID required", http.StatusBadRequest)
		return
	}

	objectID := pathParts[1]
	isPresignRequest := len(pathParts) >= 3 && pathParts[2] == "presign"

	if isPresignRequest {
		s.handleObjectPresign(w, r, objectID)
	} else {
		s.handleObjectDownload(w, r, objectID)
	}
}

// handleObjectDownload handles GET /objects/:id for authenticated download
func (s *Server) handleObjectDownload(w http.ResponseWriter, r *http.Request, key string) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Check authentication/authorization (simple signature verification)
	if !s.isAuthorized(r, key) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// Get object from storage backend
	rc, size, ctype, err := s.Backend.Get(r.Context(), key)
	if err != nil {
		http.Error(w, "Object not found: "+err.Error(), http.StatusNotFound)
		return
	}
	defer rc.Close()

	// Set appropriate headers
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))

	// Stream the object content
	if _, err := io.Copy(w, rc); err != nil {
		// Log error but can't change response at this point
		fmt.Printf("Error streaming object %s: %v\n", key, err)
	}
}

// handleObjectPresign handles POST /objects/:id/presign for generating presigned URLs
func (s *Server) handleObjectPresign(w http.ResponseWriter, r *http.Request, key string) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Verify the object exists by checking metadata
	_, err := s.Store.Get(key)
	if err != nil {
		http.Error(w, "Object not found", http.StatusNotFound)
		return
	}

	// Generate presigned URL
	expires := time.Now().Add(5 * time.Minute).Unix()
	data := fmt.Sprintf("%s:%d", key, expires)

	mac := hmac.New(sha256.New, s.Secret)
	mac.Write([]byte(data))
	signature := base64.URLEncoding.EncodeToString(mac.Sum(nil))

	// Create the presigned URL
	presignedURL := fmt.Sprintf("/objects/%s?exp=%d&sig=%s", key, expires, signature)

	// Return JSON response with presigned URL and expiration
	response := map[string]interface{}{
		"url":        presignedURL,
		"expires_at": time.Unix(expires, 0).Format(time.RFC3339),
		"expires_in": 300, // 5 minutes in seconds
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}

func (s *Server) handleMultipartStart(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "Missing 'key' query parameter", http.StatusBadRequest)
		return
	}

	uploadID := uuid.New().String()
	_, err := s.MultipartStore.CreateMultipart(uploadID, key)
	if err != nil {
		http.Error(w, "Failed to create multipart upload: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{
		"upload_id": uploadID,
	})
}

func (s *Server) handleMultipartPart(w http.ResponseWriter, r *http.Request) {
	vars := strings.Split(strings.TrimPrefix(r.URL.Path, "/multipart/"), "/")
	if len(vars) < 2 {
		http.Error(w, "Invalid multipart part URL", http.StatusBadRequest)
		return
	}
	uploadID := vars[0]
	partNumberStr := vars[1]
	partNumber, err := strconv.Atoi(partNumberStr)
	if err != nil || partNumber < 1 {
		http.Error(w, "Invalid part number", http.StatusBadRequest)
		return
	}

	hasher := sha256.New()
	tmpDir := filepath.Join("./tmp/uploads", uploadID)
	os.MkdirAll(tmpDir, 0755)
	partPath := filepath.Join(tmpDir, fmt.Sprintf("part-%d", partNumber))
	partFile, err := os.Create(partPath)
	if err != nil {
		http.Error(w, "Failed to create part file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer partFile.Close()

	n, err := io.Copy(io.MultiWriter(partFile, hasher), r.Body)
	if err != nil {
		http.Error(w, "Failed to copy request body: "+err.Error(), http.StatusInternalServerError)
		return
	}
	sum := fmt.Sprintf("%x", hasher.Sum(nil))

	part := &storage.MultipartPart{
		PartNumber: partNumber,
		Size:       n,
		SHA256:     sum,
		Path:       partPath,
	}

	err = s.MultipartStore.AddMultipartPart(uploadID, part)
	if err != nil {
		http.Error(w, "Failed to add multipart part: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"part_number": partNumber,
		"size":        n,
		"sha256":      sum,
	})
}

func (s *Server) handleMultipartComplete(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimPrefix(r.URL.Path, "/multipart/")
	if uploadID == "" {
		http.Error(w, "Invalid multipart complete URL", http.StatusBadRequest)
		return
	}
	
	// Get the parts for this upload
	parts, err := s.MultipartStore.ListMultipartParts(uploadID)
	if err != nil {
		http.Error(w, "Failed to found multipart parts: "+err.Error(), http.StatusNotFound)
		return
	}

	// Complete the multipart upload to get the upload info including the key
	upload, err := s.MultipartStore.CompleteMultipart(uploadID)
	if err != nil {
		http.Error(w, "Failed to complete multipart upload: "+err.Error(), http.StatusInternalServerError)
		return
	}
	key := upload.Key

	finalPart := filepath.Join("./tmp/final", key)
	os.MkdirAll(filepath.Dir(finalPart), 0755)

	hasher := sha256.New()
	out, err := os.Create(finalPart)
	if err != nil {
		http.Error(w, "Failed to create final file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer out.Close()

	var total int64
	for _, part := range parts {
		f, err := os.Open(part.Path)
		if err != nil {
			http.Error(w, "Failed to open part file: "+err.Error(), http.StatusInternalServerError)
			return
		}
		n, err := io.Copy(io.MultiWriter(out, hasher), f)
		total += n
		if err != nil {
			http.Error(w, "Failed to copy part file: "+err.Error(), http.StatusInternalServerError)
			f.Close()
			return
		}
		f.Close()
	}

	sum := fmt.Sprintf("%x", hasher.Sum(nil))

	rc, _ := os.Open(finalPart)
	defer rc.Close()
	_, err = s.Backend.Put(r.Context(), key, rc, total, "application/octet-stream")
	if err != nil {
		http.Error(w, "Failed to store object: "+err.Error(), http.StatusInternalServerError)
		return
	}

	_ = s.Store.Create(db.ObjectMeta{
		Key:         key,
		Size:        total,
		ContentType: "application/octet-stream",
		SHA256:      sum,
		CreatedAt:   time.Now(),
	})

	json.NewEncoder(w).Encode(map[string]interface{}{
		"key":    key,
		"size":   total,
		"sha256": sum,
	})
}

// splitPath splits a URL path into components, removing empty parts
func splitPath(path string) []string {
	parts := []string{}
	for _, part := range filepath.SplitList(path) {
		if part != "" && part != "/" {
			parts = append(parts, part)
		}
	}
	// Handle the path manually since filepath.SplitList doesn't work as expected for URL paths
	if path != "" && path != "/" {
		pathClean := filepath.Clean(path)
		if pathClean[0] == '/' {
			pathClean = pathClean[1:]
		}
		if pathClean != "" {
			parts = []string{}
			for _, part := range splitString(pathClean, '/') {
				if part != "" {
					parts = append(parts, part)
				}
			}
		}
	}
	return parts
}

// splitString splits a string by delimiter
func splitString(s string, delimiter rune) []string {
	var parts []string
	var current []rune

	for _, r := range s {
		if r == delimiter {
			if len(current) > 0 {
				parts = append(parts, string(current))
				current = current[:0]
			}
		} else {
			current = append(current, r)
		}
	}

	if len(current) > 0 {
		parts = append(parts, string(current))
	}

	return parts
} // isAuthorized checks if the request is authorized to access the object
func (s *Server) isAuthorized(r *http.Request, key string) bool {
	// Check for signature-based authentication (presigned URL)
	exp := r.URL.Query().Get("exp")
	sig := r.URL.Query().Get("sig")

	if exp != "" && sig != "" {
		expTime, err := strconv.ParseInt(exp, 10, 64)
		if err != nil {
			return false
		}

		// Check if not expired
		if time.Now().Unix() > expTime {
			return false
		}

		// Verify signature
		data := fmt.Sprintf("%s:%d", key, expTime)
		mac := hmac.New(sha256.New, s.Secret)
		mac.Write([]byte(data))
		expectedSig := base64.URLEncoding.EncodeToString(mac.Sum(nil))

		return hmac.Equal([]byte(sig), []byte(expectedSig))
	}

	// For now, allow all requests without signature (you can add other auth methods here)
	// In production, you'd want proper authentication
	return true
}
