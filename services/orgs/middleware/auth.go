package middleware

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"nexus/orgs/db"
)

func jwtSecret() []byte {
	return []byte(os.Getenv("JWT_SECRET"))
}

// ParseAccessToken validates a token issued by the auth service. Both
// services must share the same JWT_SECRET env var.
func ParseAccessToken(tokenStr string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return jwtSecret(), nil
	})
	if err != nil || !token.Valid {
		return nil, errors.New("invalid token")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("invalid claims")
	}
	return claims, nil
}

// RequireAuth verifies the bearer token and injects user_id/email into context.
func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" || !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		tokenStr := strings.TrimPrefix(header, "Bearer ")
		claims, err := ParseAccessToken(tokenStr)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		c.Set("user_id", claims["user_id"])
		c.Set("email", claims["email"])
		c.Next()
	}
}

// RequireOrgRole checks that the authenticated user belongs to the org given
// by the :id URL param, with one of the allowed roles. Must run after
// RequireAuth. On success it stashes the caller's role in context as "role".
func RequireOrgRole(allowed ...string) gin.HandlerFunc {
	allowedSet := make(map[string]bool, len(allowed))
	for _, r := range allowed {
		allowedSet[r] = true
	}
	return func(c *gin.Context) {
		orgID := c.Param("id")
		userID := c.GetString("user_id")

		var role string
		err := db.Pool.QueryRow(context.Background(),
			`SELECT role FROM org_members WHERE org_id = $1 AND user_id = $2`,
			orgID, userID,
		).Scan(&role)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "not a member of this org"})
			return
		}
		if !allowedSet[role] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient role for this action"})
			return
		}
		c.Set("role", role)
		c.Next()
	}
}
