-- name: OffKillSwitches :many
-- The given keys that are switched off (a key with no row is on).
SELECT key FROM kill_switches
WHERE off AND key = ANY (sqlc.arg(keys)::text[])
ORDER BY key;

-- name: ListKillSwitches :many
SELECT key, off, reason, changed_by, changed_at
FROM kill_switches
ORDER BY key;

-- name: UpsertKillSwitch :one
INSERT INTO kill_switches (key, off, reason, changed_by, changed_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (key) DO UPDATE
SET off = EXCLUDED.off, reason = EXCLUDED.reason, changed_by = EXCLUDED.changed_by, changed_at = EXCLUDED.changed_at
RETURNING key, off, reason, changed_by, changed_at;

-- name: InsertKillSwitchChange :exec
INSERT INTO kill_switch_changes (key, off, reason, actor_id, changed_at)
VALUES ($1, $2, $3, $4, $5);
