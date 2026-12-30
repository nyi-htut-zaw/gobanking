package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
)

// AuditRepository persists and queries append-only audit log entries.
type AuditRepository interface {
	Create(ctx context.Context, entry *domain.AuditLog) error
	List(ctx context.Context, filter domain.AuditFilter) (domain.PaginatedResult[domain.AuditLog], error)
}

// PgAuditRepository implements AuditRepository using pgx and TxManager.
type PgAuditRepository struct {
	txMgr database.TxManager
}

// NewAuditRepository constructs a PgAuditRepository.
func NewAuditRepository(txMgr database.TxManager) *PgAuditRepository {
	return &PgAuditRepository{txMgr: txMgr}
}

// Create inserts a new immutable audit log entry, automatically participating in any active context transaction.
func (r *PgAuditRepository) Create(ctx context.Context, entry *domain.AuditLog) error {
	var actorRole *string
	if entry.ActorRole != nil {
		roleStr := string(*entry.ActorRole)
		actorRole = &roleStr
	}

	var oldVals any
	if len(entry.OldValues) > 0 {
		oldVals = []byte(entry.OldValues)
	}
	var newVals any
	if len(entry.NewValues) > 0 {
		newVals = []byte(entry.NewValues)
	}

	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		INSERT INTO audit_logs (
			actor_user_id, actor_role, action, entity_type, entity_id,
			old_values, new_values, ip_address, user_agent, request_id
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at
	`,
		entry.ActorUserID,
		actorRole,
		entry.Action,
		entry.EntityType,
		entry.EntityID,
		oldVals,
		newVals,
		entry.IPAddress,
		entry.UserAgent,
		entry.RequestID,
	).Scan(&entry.ID, &entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}

	return nil
}

// List retrieves paginated audit logs matching optional filter criteria.
func (r *PgAuditRepository) List(ctx context.Context, filter domain.AuditFilter) (domain.PaginatedResult[domain.AuditLog], error) {
	var conditions []string
	var args []any
	argIdx := 1

	if filter.ActorUserID != nil {
		conditions = append(conditions, fmt.Sprintf("actor_user_id = $%d", argIdx))
		args = append(args, *filter.ActorUserID)
		argIdx++
	}
	if strings.TrimSpace(filter.EntityType) != "" {
		conditions = append(conditions, fmt.Sprintf("entity_type = $%d", argIdx))
		args = append(args, strings.ToUpper(strings.TrimSpace(filter.EntityType)))
		argIdx++
	}
	if filter.EntityID != nil {
		conditions = append(conditions, fmt.Sprintf("entity_id = $%d", argIdx))
		args = append(args, *filter.EntityID)
		argIdx++
	}
	if strings.TrimSpace(filter.Action) != "" {
		conditions = append(conditions, fmt.Sprintf("action = $%d", argIdx))
		args = append(args, strings.ToUpper(strings.TrimSpace(filter.Action)))
		argIdx++
	}
	if filter.From != nil {
		conditions = append(conditions, fmt.Sprintf("created_at >= $%d", argIdx))
		args = append(args, *filter.From)
		argIdx++
	}
	if filter.To != nil {
		conditions = append(conditions, fmt.Sprintf("created_at <= $%d", argIdx))
		args = append(args, *filter.To)
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	conn := r.txMgr.Conn(ctx)

	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM audit_logs %s", whereClause)
	var totalCount int64
	if err := conn.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.AuditLog]{}, fmt.Errorf("count audit logs: %w", err)
	}

	page, pageSize, limit, offset := filter.Pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	listSQL := fmt.Sprintf(`
		SELECT
			id, actor_user_id, actor_role, action, entity_type, entity_id,
			old_values, new_values, ip_address, user_agent, request_id, created_at
		FROM audit_logs
		%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1)

	rows, err := conn.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.AuditLog]{}, fmt.Errorf("query audit logs: %w", err)
	}
	defer rows.Close()

	items := make([]domain.AuditLog, 0)
	for rows.Next() {
		var item domain.AuditLog
		var roleStr *string
		var oldBytes, newBytes []byte
		if err := rows.Scan(
			&item.ID,
			&item.ActorUserID,
			&roleStr,
			&item.Action,
			&item.EntityType,
			&item.EntityID,
			&oldBytes,
			&newBytes,
			&item.IPAddress,
			&item.UserAgent,
			&item.RequestID,
			&item.CreatedAt,
		); err != nil {
			return domain.PaginatedResult[domain.AuditLog]{}, fmt.Errorf("scan audit log: %w", err)
		}
		if roleStr != nil {
			rRole := domain.Role(*roleStr)
			item.ActorRole = &rRole
		}
		if len(oldBytes) > 0 {
			item.OldValues = oldBytes
		}
		if len(newBytes) > 0 {
			item.NewValues = newBytes
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.AuditLog]{}, fmt.Errorf("iterate audit logs: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}
