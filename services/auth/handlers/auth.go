package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"nexus/auth/db"
	"nexus/auth/middleware"
	"nexus/auth/models"
)

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Register creates a new user with a hashed password.
func Register(c *gin.Context) {
	var req models.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	id := uuid.NewString()
	var createdAt time.Time
	err = db.Pool.QueryRow(context.Background(),
		`INSERT INTO users (id, email, password_hash, display_name) VALUES ($1, $2, $3, $4) RETURNING created_at`,
		id, req.Email, string(hash), req.DisplayName,
	).Scan(&createdAt)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "email already registered"})
		return
	}

	issueTokenPair(c, id, req.Email, req.DisplayName, createdAt)
}

// Login verifies credentials and issues a token pair.
func Login(c *gin.Context) {
	var req models.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var id, displayName string
	var passwordHash string
	var createdAt time.Time
	err := db.Pool.QueryRow(context.Background(),
		`SELECT id, display_name, password_hash, created_at FROM users WHERE email = $1`,
		req.Email,
	).Scan(&id, &displayName, &passwordHash, &createdAt)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
		return
	}

	issueTokenPair(c, id, req.Email, displayName, createdAt)
}

// issueTokenPair generates an access + refresh token, persists the refresh
// token hash, and writes the AuthResponse to the client.
func issueTokenPair(c *gin.Context, userID, email, displayName string, createdAt time.Time) {
	access, err := middleware.GenerateAccessToken(userID, email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate token"})
		return
	}

	refresh := uuid.NewString() + uuid.NewString() // random opaque token
	ttlHours, _ := strconv.Atoi(os.Getenv("JWT_REFRESH_TTL_HOURS"))
	if ttlHours == 0 {
		ttlHours = 168
	}
	expiresAt := time.Now().Add(time.Duration(ttlHours) * time.Hour)

	_, err = db.Pool.Exec(context.Background(),
		`INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		uuid.NewString(), userID, hashToken(refresh), expiresAt,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to persist refresh token"})
		return
	}

	c.JSON(http.StatusOK, models.AuthResponse{
		AccessToken:  access,
		RefreshToken: refresh,
		User: models.User{
			ID:          userID,
			Email:       email,
			DisplayName: displayName,
			CreatedAt:   createdAt,
		},
	})
}

// Refresh exchanges a valid refresh token for a new access token.
func Refresh(c *gin.Context) {
	var body struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var userID, email string
	err := db.Pool.QueryRow(context.Background(),
		`SELECT u.id, u.email
		 FROM refresh_tokens rt
		 JOIN users u ON u.id = rt.user_id
		 WHERE rt.token_hash = $1 AND rt.revoked = false AND rt.expires_at > now()`,
		hashToken(body.RefreshToken),
	).Scan(&userID, &email)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired refresh token"})
		return
	}

	access, err := middleware.GenerateAccessToken(userID, email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate token"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": access})
}

// Me returns the currently authenticated user (protected route).
func Me(c *gin.Context) {
	userID := c.GetString("user_id")
	var user models.User
	err := db.Pool.QueryRow(context.Background(),
		`SELECT id, email, display_name, created_at FROM users WHERE id = $1`,
		userID,
	).Scan(&user.ID, &user.Email, &user.DisplayName, &user.CreatedAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	c.JSON(http.StatusOK, user)
}
