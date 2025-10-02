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
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type Server struct {
	Store          db.MetadataStore
	Backend        storage.StorageBackend
	Secret         []byte
	MultipartStore db.MultipartStore
}

func NewServer(store db.MetadataStore, backend storage.StorageBackend, secret []byte, multipartStore db.MultipartStore) *Server {
	return &Server{
		Store:          store,
		Backend:        backend,
		Secret:         secret,
		MultipartStore: multipartStore,
	}
}

func (s *Server) Routes() http.Handler {
	r := mux.NewRouter()

	// Legacy endpoints (keeping for backward compatibility)
	r.HandleFunc("/upload", s.handleUpload)
	r.PathPrefix("/meta/").HandlerFunc(s.handleMetadata)
	r.PathPrefix("/presign/").HandlerFunc(s.handlePresign)

	// REST API endpoints
	r.HandleFunc("/objects", s.handleObjects).Methods("POST")
	r.PathPrefix("/objects/").HandlerFunc(s.handleObjectsWithPath)

	// Multipart upload endpoints
	r.HandleFunc("/multipart/start", s.handleMultipartStart).Methods("POST")
	r.HandleFunc("/multipart/{uploadID}/parts", s.handleMultipartList).Methods("GET")
	r.HandleFunc("/multipart/{uploadID}/{partNumber}", s.handleMultipartPart).Methods("PUT")
	r.HandleFunc("/multipart/{uploadID}", s.handleMultipartComplete).Methods("POST")
	r.HandleFunc("/multipart/{uploadID}", s.handleMultipartAbort).Methods("DELETE")

	return r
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
	vars := mux.Vars(r)
	uploadID := vars["uploadID"]
	partNumberStr := vars["partNumber"]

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

	part := &db.MultipartPart{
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
	vars := mux.Vars(r)
	uploadID := vars["uploadID"]

	if uploadID == "" {
		http.Error(w, "Invalid multipart complete URL", http.StatusBadRequest)
		return
	}

	// Complete the multipart upload - this consolidates parts and creates final file
	upload, err := s.MultipartStore.CompleteMultipart(uploadID)
	if err != nil {
		http.Error(w, "Failed to complete multipart upload: "+err.Error(), http.StatusInternalServerError)
		return
	}

	key := upload.Key

	// The CompleteMultipart has already created the consolidated file at baseDir/key
	// We need to get the file from where FSStore created it and move it to backend storage

	// Try common base directories - this should match what's configured in main.go
	possiblePaths := []string{
		filepath.Join("./data/multipart", key),
		filepath.Join("./data", key),
		key, // In case it's in current directory
	}

	var finalFile *os.File
	var finalPath string
	for _, path := range possiblePaths {
		if file, err := os.Open(path); err == nil {
			finalFile = file
			finalPath = path
			break
		}
	}

	if finalFile == nil {
		http.Error(w, "Failed to find consolidated file after multipart completion", http.StatusInternalServerError)
		return
	}
	defer finalFile.Close()

	// Get file info for size
	fileInfo, err := finalFile.Stat()
	if err != nil {
		http.Error(w, "Failed to get file info: "+err.Error(), http.StatusInternalServerError)
		return
	}
	total := fileInfo.Size()

	// Calculate SHA256 hash while storing in backend
	hasher := sha256.New()
	finalFile.Seek(0, 0) // Reset to beginning

	// Use TeeReader to hash while storing
	teeReader := io.TeeReader(finalFile, hasher)
	_, err = s.Backend.Put(r.Context(), key, teeReader, total, "application/octet-stream")
	if err != nil {
		http.Error(w, "Failed to store object in backend: "+err.Error(), http.StatusInternalServerError)
		return
	}

	sum := fmt.Sprintf("%x", hasher.Sum(nil))

	// Store metadata
	err = s.Store.Create(db.ObjectMeta{
		Key:         key,
		Size:        total,
		ContentType: "application/octet-stream",
		SHA256:      sum,
		CreatedAt:   time.Now(),
	})
	if err != nil {
		http.Error(w, "Failed to store metadata: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Clean up the temporary consolidated file
	os.Remove(finalPath)

	json.NewEncoder(w).Encode(map[string]interface{}{
		"key":    key,
		"size":   total,
		"sha256": sum,
	})
}

func (s *Server) handleMultipartList(w http.ResponseWriter, r *http.Request) {
	uploadID := mux.Vars(r)["uploadID"]

	paths, err := s.MultipartStore.ListMultipartParts(uploadID)
	if err != nil {
		http.Error(w, "Failed to list multipart parts: "+err.Error(), http.StatusInternalServerError)
		return
	}

	type respPart struct {
		PartNumber int    `json:"part_number"`
		Size       int64  `json:"size"`
		SHA256     string `json:"sha256"`
	}

	respParts := make([]respPart, 0, len(paths))
	for _, p := range paths {
		respParts = append(respParts, respPart{
			PartNumber: p.PartNumber,
			Size:       p.Size,
			SHA256:     p.SHA256,
		})
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"upload_id": uploadID,
		"parts":     respParts,
	})
}

func (s *Server) handleMultipartAbort(w http.ResponseWriter, r *http.Request) {
	uploadID := mux.Vars(r)["uploadID"]

	if err := s.MultipartStore.AbortMultipart(uploadID); err != nil {
		http.Error(w, "Failed to abort multipart upload: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{
		"upload_id": uploadID,
		"status":    "aborted",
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
