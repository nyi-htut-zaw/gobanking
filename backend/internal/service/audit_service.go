package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// RecordAuditParams specifies the event details to record in audit_logs.
type RecordAuditParams struct {
	ActorUserID *uuid.UUID
	ActorRole   *domain.Role
	Action      string
	EntityType  string
	EntityID    *uuid.UUID
	OldValues   any
	NewValues   any
}

// AuditService manages security and financial audit trail recording and querying.
type AuditService struct {
	repo repository.AuditRepository
}

// NewAuditService constructs an AuditService.
func NewAuditService(repo repository.AuditRepository) *AuditService {
	return &AuditService{repo: repo}
}

// Record serializes snapshots and writes an immutable audit entry, inheriting Actor and RequestMeta
// from ctx when not explicitly provided in params.
func (s *AuditService) Record(ctx context.Context, params RecordAuditParams) error {
	actorID := params.ActorUserID
	actorRole := params.ActorRole

	if actor, ok := domain.ActorFromContext(ctx); ok {
		if actorID == nil && actor.UserID != uuid.Nil {
			uid := actor.UserID
			actorID = &uid
		}
		if actorRole == nil && actor.Role != "" {
			r := actor.Role
			actorRole = &r
		}
	}

	meta := domain.RequestMetaFromContext(ctx)

	oldJSON, err := marshalOptionalJSON(params.OldValues)
	if err != nil {
		return fmt.Errorf("marshal audit old_values: %w", err)
	}
	newJSON, err := marshalOptionalJSON(params.NewValues)
	if err != nil {
		return fmt.Errorf("marshal audit new_values: %w", err)
	}

	entry := &domain.AuditLog{
		ActorUserID: actorID,
		ActorRole:   actorRole,
		Action:      params.Action,
		EntityType:  params.EntityType,
		EntityID:    params.EntityID,
		OldValues:   oldJSON,
		NewValues:   newJSON,
		IPAddress:   meta.IPAddress,
		UserAgent:   meta.UserAgent,
		RequestID:   meta.RequestID,
	}
	return s.repo.Create(ctx, entry)
}

// List returns paginated audit logs; restricted strictly to ADMIN principals.
func (s *AuditService) List(ctx context.Context, actor domain.Actor, filter domain.AuditFilter) (domain.PaginatedResult[domain.AuditLog], error) {
	if actor.Role != domain.RoleAdmin {
		return domain.PaginatedResult[domain.AuditLog]{}, domain.NewError(
			domain.CodeForbidden,
			"only ADMIN users can inspect system audit logs",
			domain.ErrForbidden,
		)
	}
	return s.repo.List(ctx, filter)
}

func marshalOptionalJSON(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	if raw, ok := v.(json.RawMessage); ok {
		return raw, nil
	}
	bytes, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(bytes) == "null" {
		return nil, nil
	}
	return json.RawMessage(bytes), nil
}
