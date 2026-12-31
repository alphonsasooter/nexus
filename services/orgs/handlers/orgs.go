package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nexus/orgs/db"
	"nexus/orgs/models"
)

// CreateOrg creates a new org and makes the caller its admin.
func CreateOrg(c *gin.Context) {
	var req models.CreateOrgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID := c.GetString("user_id")

	ctx := context.Background()
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start transaction"})
		return
	}
	defer tx.Rollback(ctx)

	orgID := uuid.NewString()
	var createdAt time.Time
	err = tx.QueryRow(ctx,
		`INSERT INTO orgs (id, name, slug) VALUES ($1, $2, $3) RETURNING created_at`,
		orgID, req.Name, req.Slug,
	).Scan(&createdAt)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "org slug already taken"})
		return
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO org_members (id, org_id, user_id, role) VALUES ($1, $2, $3, 'admin')`,
		uuid.NewString(), orgID, userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to add creator as admin"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to commit transaction"})
		return
	}

	c.JSON(http.StatusCreated, models.Org{
		ID:        orgID,
		Name:      req.Name,
		Slug:      req.Slug,
		CreatedAt: createdAt,
		Role:      "admin",
	})
}

// ListMyOrgs returns every org the caller belongs to, with their role in each.
func ListMyOrgs(c *gin.Context) {
	userID := c.GetString("user_id")
	rows, err := db.Pool.Query(context.Background(),
		`SELECT o.id, o.name, o.slug, o.created_at, m.role
		 FROM orgs o
		 JOIN org_members m ON m.org_id = o.id
		 WHERE m.user_id = $1
		 ORDER BY o.created_at DESC`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list orgs"})
		return
	}
	defer rows.Close()

	orgs := []models.Org{}
	for rows.Next() {
		var o models.Org
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.CreatedAt, &o.Role); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read org row"})
			return
		}
		orgs = append(orgs, o)
	}
	c.JSON(http.StatusOK, orgs)
}

// GetOrg returns a single org's details. Requires membership (any role) —
// enforced by RequireOrgRole in the route setup.
func GetOrg(c *gin.Context) {
	orgID := c.Param("id")
	var o models.Org
	err := db.Pool.QueryRow(context.Background(),
		`SELECT id, name, slug, created_at FROM orgs WHERE id = $1`,
		orgID,
	).Scan(&o.ID, &o.Name, &o.Slug, &o.CreatedAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "org not found"})
		return
	}
	o.Role = c.GetString("role")
	c.JSON(http.StatusOK, o)
}

// ListMembers returns every member of an org. Any member (admin/member/viewer) can view.
func ListMembers(c *gin.Context) {
	orgID := c.Param("id")
	rows, err := db.Pool.Query(context.Background(),
		`SELECT u.id, u.email, u.display_name, m.role, m.created_at
		 FROM org_members m
		 JOIN users u ON u.id = m.user_id
		 WHERE m.org_id = $1
		 ORDER BY m.created_at ASC`,
		orgID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list members"})
		return
	}
	defer rows.Close()

	members := []models.Member{}
	for rows.Next() {
		var m models.Member
		if err := rows.Scan(&m.UserID, &m.Email, &m.DisplayName, &m.Role, &m.JoinedAt); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read member row"})
			return
		}
		members = append(members, m)
	}
	c.JSON(http.StatusOK, members)
}

// InviteMember creates a pending invite for an email address. Admin only.
// In a real deployment this would email a signup/accept link; here it
// returns the token directly so you can test the accept flow.
func InviteMember(c *gin.Context) {
	orgID := c.Param("id")
	inviterID := c.GetString("user_id")

	var req models.InviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	token := uuid.NewString() + uuid.NewString()
	expiresAt := time.Now().Add(7 * 24 * time.Hour)

	_, err := db.Pool.Exec(context.Background(),
		`INSERT INTO org_invites (id, org_id, email, role, token, invited_by, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		uuid.NewString(), orgID, req.Email, req.Role, token, inviterID, expiresAt,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create invite"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"invite_token": token,
		"expires_at":   expiresAt,
		"note":         "In production this token is emailed as a link; returned here for local testing.",
	})
}

// AcceptInvite lets the currently authenticated user redeem an invite token.
// The invite's email must match the caller's JWT email claim.
func AcceptInvite(c *gin.Context) {
	var req models.AcceptInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID := c.GetString("user_id")
	callerEmail := c.GetString("email")

	ctx := context.Background()
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start transaction"})
		return
	}
	defer tx.Rollback(ctx)

	var inviteID, orgID, inviteEmail, role string
	var expiresAt time.Time
	var accepted bool
	err = tx.QueryRow(ctx,
		`SELECT id, org_id, email, role, expires_at, accepted
		 FROM org_invites WHERE token = $1 FOR UPDATE`,
		req.Token,
	).Scan(&inviteID, &orgID, &inviteEmail, &role, &expiresAt, &accepted)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "invite not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to look up invite"})
		return
	}

	if accepted {
		c.JSON(http.StatusConflict, gin.H{"error": "invite already used"})
		return
	}
	if time.Now().After(expiresAt) {
		c.JSON(http.StatusGone, gin.H{"error": "invite expired"})
		return
	}
	if inviteEmail != callerEmail {
		c.JSON(http.StatusForbidden, gin.H{"error": "invite was issued to a different email"})
		return
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO org_members (id, org_id, user_id, role)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (org_id, user_id) DO UPDATE SET role = EXCLUDED.role`,
		uuid.NewString(), orgID, userID, role,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to add member"})
		return
	}

	_, err = tx.Exec(ctx, `UPDATE org_invites SET accepted = true WHERE id = $1`, inviteID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to finalize invite"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to commit transaction"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"org_id": orgID, "role": role})
}

// UpdateMemberRole changes another member's role. Admin only.
func UpdateMemberRole(c *gin.Context) {
	orgID := c.Param("id")
	targetUserID := c.Param("userId")

	var req models.UpdateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	tag, err := db.Pool.Exec(context.Background(),
		`UPDATE org_members SET role = $1 WHERE org_id = $2 AND user_id = $3`,
		req.Role, orgID, targetUserID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update role"})
		return
	}
	if tag.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "member not found in this org"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"org_id": orgID, "user_id": targetUserID, "role": req.Role})
}

// RemoveMember removes a member from an org. Admin only.
func RemoveMember(c *gin.Context) {
	orgID := c.Param("id")
	targetUserID := c.Param("userId")

	tag, err := db.Pool.Exec(context.Background(),
		`DELETE FROM org_members WHERE org_id = $1 AND user_id = $2`,
		orgID, targetUserID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to remove member"})
		return
	}
	if tag.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "member not found in this org"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"removed": true})
}
