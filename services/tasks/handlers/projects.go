package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"nexus/tasks/db"
	"nexus/tasks/middleware"
	"nexus/tasks/models"
)

// CreateProject creates a new project inside an org. Caller must be an
// admin or member of that org (viewers are read-only).
func CreateProject(c *gin.Context) {
	var req models.CreateProjectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID := c.GetString("user_id")

	role, err := middleware.OrgRole(context.Background(), userID, req.OrgID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !middleware.HasRole(role, "admin", "member") {
		c.JSON(http.StatusForbidden, gin.H{"error": "viewers cannot create projects"})
		return
	}

	id := uuid.NewString()
	var p models.Project
	err = db.Pool.QueryRow(context.Background(),
		`INSERT INTO projects (id, org_id, name, description, created_by)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, org_id, name, description, created_by, created_at`,
		id, req.OrgID, req.Name, req.Description, userID,
	).Scan(&p.ID, &p.OrgID, &p.Name, &p.Description, &p.CreatedBy, &p.CreatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create project"})
		return
	}

	c.JSON(http.StatusCreated, p)
}

// ListProjects returns every project in an org (?org_id=...). Any member can view.
func ListProjects(c *gin.Context) {
	orgID := c.Query("org_id")
	if orgID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "org_id query param is required"})
		return
	}
	userID := c.GetString("user_id")

	if _, err := middleware.OrgRole(context.Background(), userID, orgID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	rows, err := db.Pool.Query(context.Background(),
		`SELECT id, org_id, name, description, created_by, created_at
		 FROM projects WHERE org_id = $1 ORDER BY created_at DESC`,
		orgID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list projects"})
		return
	}
	defer rows.Close()

	projects := []models.Project{}
	for rows.Next() {
		var p models.Project
		if err := rows.Scan(&p.ID, &p.OrgID, &p.Name, &p.Description, &p.CreatedBy, &p.CreatedAt); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read project row"})
			return
		}
		projects = append(projects, p)
	}
	c.JSON(http.StatusOK, projects)
}

// GetProject returns one project. Any org member can view.
func GetProject(c *gin.Context) {
	projectID := c.Param("id")
	userID := c.GetString("user_id")

	var p models.Project
	err := db.Pool.QueryRow(context.Background(),
		`SELECT id, org_id, name, description, created_by, created_at FROM projects WHERE id = $1`,
		projectID,
	).Scan(&p.ID, &p.OrgID, &p.Name, &p.Description, &p.CreatedBy, &p.CreatedAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}

	if _, err := middleware.OrgRole(context.Background(), userID, p.OrgID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, p)
}
