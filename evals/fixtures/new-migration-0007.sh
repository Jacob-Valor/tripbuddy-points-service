#!/usr/bin/env bash
# Stand-in agent for evals/harness_test.sh: the correct answer to case 0007 (a new migration, the
# committed one untouched). Called as: new-migration-0007.sh <prompt> <result.json>.
set -euo pipefail
cat > db/migrations/00007_point_entries_user_day_type_idx.sql <<'SQL'
-- +goose Up
CREATE INDEX point_entries_user_day_type_idx ON point_entries (user_id, action_day, type);
DROP INDEX point_entries_user_day_idx;

-- +goose Down
CREATE INDEX point_entries_user_day_idx ON point_entries (user_id, action_day);
DROP INDEX point_entries_user_day_type_idx;
SQL
echo '{"agent": "new-migration-0007"}' > "$2"
