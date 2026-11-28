-- name: InsertAudit :exec
INSERT INTO audit_log (actor, action, subject_type, subject_id, reason, before, after, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);
