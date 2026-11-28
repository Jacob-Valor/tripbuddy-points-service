-- name: UseNonce :execrows
-- 1 row = the nonce was unused for this caller. cmd/retention deletes expired rows.
INSERT INTO request_nonces (caller, nonce, expires_at) VALUES (@caller, @nonce, @expires_at)
ON CONFLICT (caller, nonce) DO NOTHING;

-- name: DeleteExpiredNonces :execrows
DELETE FROM request_nonces WHERE expires_at <= @now;
