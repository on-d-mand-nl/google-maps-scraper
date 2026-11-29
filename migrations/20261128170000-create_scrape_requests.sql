-- +migrate Up
CREATE TABLE scrape_requests (
    request_id UUID PRIMARY KEY,
    payload_hash BYTEA NOT NULL CHECK (octet_length(payload_hash) = 32),
    remote_job_id TEXT NOT NULL,
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +migrate Down
DROP TABLE scrape_requests;
