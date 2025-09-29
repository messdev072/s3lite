CREATE TABLE objects (
    key TEXT PRIMARY KEY,
    size BIGINT NOT NULL,
    content_type TEXT,
    sha256 CHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);