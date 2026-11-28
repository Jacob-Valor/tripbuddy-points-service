-- Intent 0015 (architecture review of draft 16, finding #2): signed internal calls carry a
-- single-use X-Nonce, as payments and identity do. A nonce is unique per caller (the secret that
-- signed it: events or admin) and kept past the ±300 s clock window (authn.NonceTTL), so a replay
-- is refused for as long as its timestamp is valid. cmd/retention deletes expired rows.

-- +goose Up
CREATE TABLE request_nonces (
    caller     text        NOT NULL,
    nonce      text        NOT NULL CHECK (char_length(nonce) BETWEEN 1 AND 128),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (caller, nonce)
);

CREATE INDEX request_nonces_expires_idx ON request_nonces (expires_at);

-- +goose Down
DROP TABLE request_nonces;
