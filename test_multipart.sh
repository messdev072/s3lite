#!/bin/bash

# Test script for s3lite multipart upload functionality

echo "Testing s3lite multipart upload endpoints..."

BASE_URL="http://localhost:8081"

# Test 1: Start multipart upload
echo -e "\n=== Test 1: Start multipart upload ==="
UPLOAD_RESPONSE=$(curl -s -X POST "$BASE_URL/multipart/start?key=test-multipart.txt")
echo "Start multipart response: $UPLOAD_RESPONSE"

# Extract upload ID from response
UPLOAD_ID=$(echo "$UPLOAD_RESPONSE" | jq -r '.upload_id' 2>/dev/null)

if [ "$UPLOAD_ID" == "null" ] || [ -z "$UPLOAD_ID" ]; then
    echo "Failed to start multipart upload"
    exit 1
fi

echo "Upload ID: $UPLOAD_ID"

# Test 2: Upload part 1
echo -e "\n=== Test 2: Upload part 1 ==="
echo "This is part 1 of the multipart upload test." > part1.txt
curl -X PUT \
  -H "Content-Type: text/plain" \
  --data-binary @part1.txt \
  "$BASE_URL/multipart/$UPLOAD_ID/1" \
  -w "\nHTTP Status: %{http_code}\n"

# Test 3: Upload part 2
echo -e "\n=== Test 3: Upload part 2 ==="
echo "This is part 2 of the multipart upload test." > part2.txt
curl -X PUT \
  -H "Content-Type: text/plain" \
  --data-binary @part2.txt \
  "$BASE_URL/multipart/$UPLOAD_ID/2" \
  -w "\nHTTP Status: %{http_code}\n"

# Test 4: List multipart parts
echo -e "\n=== Test 4: List multipart parts ==="
LIST_RESPONSE=$(curl -s -X GET "$BASE_URL/multipart/$UPLOAD_ID/parts")
echo "List parts response:"
echo "$LIST_RESPONSE" | jq '.' 2>/dev/null || echo "$LIST_RESPONSE"

# Verify we have 2 parts
PART_COUNT=$(echo "$LIST_RESPONSE" | jq '.parts | length' 2>/dev/null)
if [ "$PART_COUNT" == "2" ]; then
    echo "✅ Successfully listed $PART_COUNT parts"
else
    echo "⚠️  Expected 2 parts, got: $PART_COUNT"
fi

# Test 5: Complete multipart upload
echo -e "\n=== Test 5: Complete multipart upload ==="
curl -X POST \
  "$BASE_URL/multipart/$UPLOAD_ID" \
  -w "\nHTTP Status: %{http_code}\n" \
  -s | jq '.' 2>/dev/null || echo "Response received"

# Test 6: Download the completed object
echo -e "\n=== Test 6: Download completed object ==="
curl -X GET \
  "$BASE_URL/objects/test-multipart.txt" \
  -w "\nHTTP Status: %{http_code}\n"

# Cleanup
rm -f part1.txt part2.txt

echo -e "\n=== Multipart upload tests completed ==="