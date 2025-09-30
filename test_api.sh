#!/bin/bash

# Test script for s3lite REST API endpoints

echo "Testing s3lite REST API endpoints..."

# Start server in background (using memory store)
echo "Starting s3lite server..."
go run ./cmd/s3lite-server &
SERVER_PID=$!

# Wait for server to start
sleep 2

# Test 1: POST /objects (Simple upload)
echo -e "\n=== Test 1: POST /objects (Upload) ==="
echo "Hello, World! This is a test file." > test_upload.txt

curl -X POST \
  -H "Content-Type: text/plain" \
  -d @test_upload.txt \
  "http://localhost:8080/objects?key=test.txt" \
  -w "\nHTTP Status: %{http_code}\n"

# Test 2: GET /objects/:id (Simple download)
echo -e "\n=== Test 2: GET /objects/test.txt (Download) ==="
curl -X GET \
  "http://localhost:8080/objects/test.txt" \
  -w "\nHTTP Status: %{http_code}\n"

# Test 3: Test legacy presigned URL
echo -e "\n=== Test 3: Legacy Presigned URL ==="
PRESIGNED_URL=$(curl -s "http://localhost:8080/presign/test.txt")
echo "Legacy Presigned URL: $PRESIGNED_URL"

echo -e "\n=== Test 4: Download with legacy presigned URL ==="
curl -X GET \
  "http://localhost:8080$PRESIGNED_URL" \
  -w "\nHTTP Status: %{http_code}\n"

# Test 5: Test new REST presigned URL endpoint
echo -e "\n=== Test 5: POST /objects/test.txt/presign (New REST endpoint) ==="
curl -X POST \
  "http://localhost:8080/objects/test.txt/presign" \
  -w "\nHTTP Status: %{http_code}\n" \
  -s | jq '.' 2>/dev/null || echo "Response received"

# Test 6: Use the new presigned URL
echo -e "\n=== Test 6: Download with new presigned URL ==="
NEW_PRESIGNED=$(curl -s -X POST "http://localhost:8080/objects/test.txt/presign" | jq -r '.url' 2>/dev/null)
if [ "$NEW_PRESIGNED" != "null" ] && [ -n "$NEW_PRESIGNED" ]; then
  echo "New presigned URL: $NEW_PRESIGNED"
  curl -X GET \
    "http://localhost:8080$NEW_PRESIGNED" \
    -w "\nHTTP Status: %{http_code}\n"
else
  echo "Failed to get new presigned URL"
fi

# Test 7: Get metadata
echo -e "\n=== Test 7: Get metadata ==="
curl -X GET \
  "http://localhost:8080/meta/test.txt" \
  -w "\nHTTP Status: %{http_code}\n"

# Cleanup
rm -f test_upload.txt
kill $SERVER_PID 2>/dev/null
echo -e "\n=== Tests completed ==="