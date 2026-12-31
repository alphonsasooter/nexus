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

// projectOrgID looks up which org a project belongs to.
func projectOrgID(ctx context.Context, projectID string) (string, error) {
	var orgID string
	err := db.Pool.QueryRow(ctx, `SELECT org_id FROM projects WHERE id = $1`, projectID).Scan(&orgID)
	return orgID, err
}

// taskOrgID looks up which org a task belongs to.
func taskOrgID(ctx context.Context, taskID string) (string, error) {
	var orgID string
	err := db.Pool.QueryRow(ctx, `SELECT org_id FROM tasks WHERE id = $1`, taskID).Scan(&orgID)
	return orgID, err
}

// CreateTask creates a task inside a project. Admin/member only.
func CreateTask(c *gin.Context) {
	projectID := c.Param("id")
	userID := c.GetString("user_id")

	orgID, err := projectOrgID(context.Background(), projectID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	role, err := middleware.OrgRole(context.Background(), userID, orgID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !middleware.HasRole(role, "admin", "member") {
		c.JSON(http.StatusForbidden, gin.H{"error": "viewers cannot create tasks"})
		return
	}

	var req models.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	id := uuid.NewString()
	var t models.Task
	err = db.Pool.QueryRow(context.Background(),
		`INSERT INTO tasks (id, project_id, org_id, title, description, assigned_to, due_date, created_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, project_id, org_id, title, description, status, assigned_to, due_date, created_by, created_at, updated_at`,
		id, projectID, orgID, req.Title, req.Description, req.AssignedTo, req.DueDate, userID,
	).Scan(&t.ID, &t.ProjectID, &t.OrgID, &t.Title, &t.Description, &t.Status,
		&t.AssignedTo, &t.DueDate, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create task"})
		return
	}

	c.JSON(http.StatusCreated, t)
}

// ListTasks returns every task in a project. Any org member can view.
func ListTasks(c *gin.Context) {
	projectID := c.Param("id")
	userID := c.GetString("user_id")

	orgID, err := projectOrgID(context.Background(), projectID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	if _, err := middleware.OrgRole(context.Background(), userID, orgID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	rows, err := db.Pool.Query(context.Background(),
		`SELECT id, project_id, org_id, title, description, status, assigned_to, due_date, created_by, created_at, updated_at
		 FROM tasks WHERE project_id = $1 ORDER BY created_at DESC`,
		projectID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list tasks"})
		return
	}
	defer rows.Close()

	tasks := []models.Task{}
	for rows.Next() {
		var t models.Task
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.OrgID, &t.Title, &t.Description, &t.Status,
			&t.AssignedTo, &t.DueDate, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read task row"})
			return
		}
		tasks = append(tasks, t)
	}
	c.JSON(http.StatusOK, tasks)
}

// GetTask returns one task. Any org member can view.
func GetTask(c *gin.Context) {
	taskID := c.Param("id")
	userID := c.GetString("user_id")

	var t models.Task
	err := db.Pool.QueryRow(context.Background(),
		`SELECT id, project_id, org_id, title, description, status, assigned_to, due_date, created_by, created_at, updated_at
		 FROM tasks WHERE id = $1`,
		taskID,
	).Scan(&t.ID, &t.ProjectID, &t.OrgID, &t.Title, &t.Description, &t.Status,
		&t.AssignedTo, &t.DueDate, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}

	if _, err := middleware.OrgRole(context.Background(), userID, t.OrgID); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, t)
}

// UpdateTask partially updates a task (title, description, status, assignee, due date).
// Admin/member only.
func UpdateTask(c *gin.Context) {
	taskID := c.Param("id")
	userID := c.GetString("user_id")

	orgID, err := taskOrgID(context.Background(), taskID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	role, err := middleware.OrgRole(context.Background(), userID, orgID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !middleware.HasRole(role, "admin", "member") {
		c.JSON(http.StatusForbidden, gin.H{"error": "viewers cannot update tasks"})
		return
	}

	var req models.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var t models.Task
	err = db.Pool.QueryRow(context.Background(),
		`UPDATE tasks SET
			title = COALESCE($1, title),
			description = COALESCE($2, description),
			status = COALESCE($3, status),
			assigned_to = COALESCE($4, assigned_to),
			due_date = COALESCE($5, due_date),
			updated_at = now()
		 WHERE id = $6
		 RETURNING id, project_id, org_id, title, description, status, assigned_to, due_date, created_by, created_at, updated_at`,
		req.Title, req.Description, req.Status, req.AssignedTo, req.DueDate, taskID,
	).Scan(&t.ID, &t.ProjectID, &t.OrgID, &t.Title, &t.Description, &t.Status,
		&t.AssignedTo, &t.DueDate, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update task"})
		return
	}

	c.JSON(http.StatusOK, t)
}

// DeleteTask removes a task. Admin/member only.
func DeleteTask(c *gin.Context) {
	taskID := c.Param("id")
	userID := c.GetString("user_id")

	orgID, err := taskOrgID(context.Background(), taskID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	role, err := middleware.OrgRole(context.Background(), userID, orgID)
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	if !middleware.HasRole(role, "admin", "member") {
		c.JSON(http.StatusForbidden, gin.H{"error": "viewers cannot delete tasks"})
		return
	}

	tag, err := db.Pool.Exec(context.Background(), `DELETE FROM tasks WHERE id = $1`, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete task"})
		return
	}
	if tag.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
