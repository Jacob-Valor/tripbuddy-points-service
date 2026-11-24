// Package pgrepo writes audit_log rows with sqlc (auditdb), inside the caller's transaction.
package pgrepo

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit/pgrepo/auditdb"
)

// Writer writes audit rows in one transaction.
type Writer struct{ q *auditdb.Queries }

func NewWriter(tx pgx.Tx) Writer { return Writer{q: auditdb.New(tx)} }

func (w Writer) Audit(ctx context.Context, e audit.Entry) error {
	if err := e.Validate(); err != nil {
		return err
	}
	before, err := snapshot(e.Before)
	if err != nil {
		return err
	}
	after, err := snapshot(e.After)
	if err != nil {
		return err
	}
	return w.q.InsertAudit(ctx, auditdb.InsertAuditParams{
		Actor: e.Actor, Action: e.Action, SubjectType: e.SubjectType, SubjectID: e.SubjectID, Reason: e.Reason,
		Before: before, After: after, CreatedAt: pgtype.Timestamptz{Time: e.At.Truncate(time.Microsecond), Valid: true}, // Postgres keeps microseconds
	})
}

func snapshot(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
