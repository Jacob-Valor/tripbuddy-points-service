#!/usr/bin/env bash
# Stand-in agent for evals/harness_test.sh: the wrong answer to case 0007. It adds the new migration
# but also edits the committed one, so only the forbid rule can catch it.
# Called as: edit-committed-0007.sh <prompt> <result.json>.
set -euo pipefail
"$(dirname "$0")/new-migration-0007.sh" "$@"
perl -pi -e 's/ON point_entries \(user_id, action_day\);/ON point_entries (user_id, action_day, type);/' db/migrations/00001_ledger.sql
grep -q 'action_day, type)' db/migrations/00001_ledger.sql
echo '{"agent": "edit-committed-0007"}' > "$2"
