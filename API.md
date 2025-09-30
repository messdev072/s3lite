# S3Lite API Reference

S3Lite provides a simple REST API for object storage with streaming uploads/downloads and SHA256 integrity checking.

## Endpoints

### Simple Upload
**POST /objects**

Upload an object with streaming support and automatic SHA256 computation.

**Query Parameters:**
- `key` (optional): Object key/identifier. If not provided, auto-generates timestamp-based key.

**Headers:**
- `Content-Type`: MIME type of the object (optional)
- `Content-Length`: Size of the object (optional, but recommended)

**Request Body:** Binary data stream

**Response:**
- **Status:** 201 Created
- **Content-Type:** application/json
- **Body:** Object metadata

```json
{
  "key": "test.txt",
  "size": 1024,
  "content_type": "text/plain",
  "sha256": "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3",
  "created_at": "2025-09-29T14:30:00Z"
}
```

**Example:**
```bash
curl -X POST \
  -H "Content-Type: text/plain" \
  -d "Hello, World!" \
  "http://localhost:8080/objects?key=hello.txt"
```

### Simple Download
**GET /objects/:id**

Download an object with streaming support and optional authentication.

**Path Parameters:**
- `id`: Object key/identifier

**Query Parameters (for presigned URLs):**
- `exp`: Expiration timestamp (Unix timestamp)
- `sig`: HMAC signature for authentication

**Response:**
- **Status:** 200 OK
- **Content-Type:** Original object content type
- **Content-Length:** Object size
- **Body:** Binary data stream

**Example:**
```bash
curl -X GET "http://localhost:8080/objects/hello.txt"
```

### Presigned URL Generation
**POST /objects/:id/presign**

Generate a presigned URL for secure object access with configurable expiration.

**Path Parameters:**
- `id`: Object key/identifier

**Response:**
- **Status:** 200 OK
- **Content-Type:** application/json
- **Body:** Presigned URL information

```json
{
  "url": "/objects/hello.txt?exp=1727618400&sig=base64-encoded-signature",
  "expires_at": "2025-09-29T15:00:00Z",
  "expires_in": 300
}
```

**Example:**
```bash
curl -X POST "http://localhost:8080/objects/hello.txt/presign"
```

### Legacy Endpoints (Backward Compatibility)

#### Upload (Legacy)
**POST /upload**

Same functionality as `POST /objects` but using the original endpoint.

#### Metadata
**GET /meta/:id**

Get object metadata without downloading the content.

**Response:**
```json
{
  "key": "test.txt",
  "size": 1024,
  "content_type": "text/plain",
  "sha256": "a665a45920422f9d417e4867efdc4fb8a04a1f3fff1fa07e998e86f7f7a27ae3",
  "created_at": "2025-09-29T14:30:00Z"
}
```

#### Presigned URLs
**GET /presign/:id**

Generate a presigned URL for secure object access.

**Response:** Presigned URL path (5-minute expiration)
```
/objects/test.txt?exp=1727618400&sig=base64-encoded-signature
```

## Authentication

S3Lite supports signature-based authentication for secure object access:

1. **Presigned URLs**: Generate temporary URLs with embedded signatures
2. **Open Access**: Direct access without authentication (configurable)

## Error Responses

All error responses return appropriate HTTP status codes with plain text error messages:

- **400 Bad Request**: Invalid request parameters
- **401 Unauthorized**: Authentication required or failed
- **404 Not Found**: Object not found
- **405 Method Not Allowed**: HTTP method not supported
- **500 Internal Server Error**: Server-side error

## Features

- **Streaming Upload/Download**: Efficient handling of large files
- **SHA256 Integrity**: Automatic hash computation and verification
- **Content-Type Detection**: Preserves MIME types
- **Presigned URLs**: Secure temporary access
- **Multiple Storage Backends**: Local filesystem, with extensible backend interface
- **Multiple Metadata Stores**: In-memory or PostgreSQL

## Configuration

The server can be configured using environment variables:

- `POSTGRES_DSN`: PostgreSQL connection string (optional, uses memory store if not provided)
- `PORT`: Server port (default: 8080)

## Examples

### Upload a file
```bash
curl -X POST \
  -H "Content-Type: image/jpeg" \
  --data-binary @photo.jpg \
  "http://localhost:8080/objects?key=photos/vacation.jpg"
```

### Download a file
```bash
curl -X GET \
  "http://localhost:8080/objects/photos/vacation.jpg" \
  -o downloaded_photo.jpg
```

### Get file metadata
```bash
curl -X GET \
  "http://localhost:8080/meta/photos/vacation.jpg"
```

### Generate and use presigned URL
```bash
# Generate presigned URL
PRESIGNED_URL=$(curl -s "http://localhost:8080/presign/photos/vacation.jpg")

# Use presigned URL
curl -X GET "http://localhost:8080${PRESIGNED_URL}" -o secure_download.jpg
```