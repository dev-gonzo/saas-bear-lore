package tenant

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/google/uuid"
)

// WithTransaction applies the tenant setting with SET LOCAL, so pooled connections
// cannot retain context after the transaction closes.
func WithTransaction(ctx context.Context, db *sql.DB, tenantID string, fn func(*sql.Tx) error) error {
	if _, err := uuid.Parse(tenantID); err != nil {
		return fmt.Errorf("invalid tenant context")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
