package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/handler"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// AuthRequired validates Bearer JWT tokens, verifies active account state in PostgreSQL,
// and attaches domain.Actor to Request.Context().
func AuthRequired(jwtMgr *auth.JWTManager, userRepo repository.UserRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "missing Authorization header", domain.ErrUnauthorized))
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "Authorization header must use Bearer scheme", domain.ErrUnauthorized))
			c.Abort()
			return
		}

		claims, err := jwtMgr.ValidateToken(strings.TrimSpace(parts[1]))
		if err != nil {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "invalid or expired token", domain.ErrUnauthorized))
			c.Abort()
			return
		}

		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "invalid token subject", domain.ErrUnauthorized))
			c.Abort()
			return
		}

		user, err := userRepo.GetByID(c.Request.Context(), userID)
		if err != nil {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "authenticated user no longer exists", domain.ErrUnauthorized))
			c.Abort()
			return
		}
		if !user.IsActive {
			handler.RespondError(c, domain.NewError(domain.CodeForbidden, "user account is deactivated", domain.ErrForbidden))
			c.Abort()
			return
		}

		actor := domain.Actor{
			UserID:     user.ID,
			Email:      user.Email,
			FullName:   user.FullName,
			Role:       user.Role,
			CustomerID: user.CustomerID,
		}
		c.Request = c.Request.WithContext(domain.WithActor(c.Request.Context(), actor))
		c.Next()
	}
}

// RequireRoles restricts route access to principals holding at least one of the allowed roles.
func RequireRoles(allowed ...domain.Role) gin.HandlerFunc {
	allowedSet := make(map[domain.Role]struct{}, len(allowed))
	for _, r := range allowed {
		allowedSet[r] = struct{}{}
	}

	return func(c *gin.Context) {
		actor, ok := domain.ActorFromContext(c.Request.Context())
		if !ok {
			handler.RespondError(c, domain.NewError(domain.CodeUnauthorized, "authentication required", domain.ErrUnauthorized))
			c.Abort()
			return
		}

		if _, permitted := allowedSet[actor.Role]; !permitted {
			handler.RespondError(c, domain.NewError(domain.CodeForbidden, "your role does not have permission for this resource", domain.ErrForbidden))
			c.Abort()
			return
		}
		c.Next()
	}
}
