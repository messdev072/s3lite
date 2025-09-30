CREATE TABLE multipart_uploads (
    upload_id UUID PRIMARY KEY,
    key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE multipart_parts (
    upload_id UUID REFERENCES multipart_uploads(upload_id) ON DELETE CASCADE,
    part_number INT NOT NULL,
    size BIGINT NOT NULL,
    sha256 CHAR(64) NOT NULL,
    path TEXT NOT NULL,
    PRIMARY KEY (upload_id, part_number)
);