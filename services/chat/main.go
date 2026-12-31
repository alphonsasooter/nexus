package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	pool        *pgxpool.Pool
	jwtSecret   = []byte(os.Getenv("JWT_SECRET"))
	ragURL      = getenv("RAG_URL", "http://rag-service:8080")
	ollamaURL   = getenv("OLLAMA_URL", "http://ollama:11434")
	ollamaModel = getenv("OLLAMA_MODEL", "llama3.2:1b")
)

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ---------- Auth ----------

func requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		token, err := jwt.Parse(strings.TrimPrefix(header, "Bearer "), func(t *jwt.Token) (interface{}, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, errors.New("unexpected signing method")
			}
			return jwtSecret, nil
		})
		if err != nil || !token.Valid {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid claims"})
			return
		}
		userID, _ := claims["user_id"].(string)
		c.Set("user_id", userID)
		c.Next()
	}
}

func isOrgMember(ctx context.Context, userID, orgID string) bool {
	var role string
	err := pool.QueryRow(ctx,
		`SELECT role FROM org_members WHERE org_id = $1 AND user_id = $2`,
		orgID, userID,
	).Scan(&role)
	return err == nil
}

// ---------- Structured data (projects and tasks) ----------

var taskKeywords = []string{
	"task", "project", "status", "assigned", "assignee", "due", "deadline",
	"todo", "to do", "in progress", "done", "open", "overdue", "working on",
}

// wantsTaskData is a simple keyword router: only include project/task data
// when the question looks like it is about work items. Small local models
// get confused by irrelevant context, so we keep the prompt focused.
func wantsTaskData(question string) bool {
	q := strings.ToLower(question)
	for _, k := range taskKeywords {
		if strings.Contains(q, k) {
			return true
		}
	}
	return false
}

func buildTaskContext(ctx context.Context, orgID string) (string, error) {
	var sb strings.Builder

	// Summary: task counts by status per project.
	rows, err := pool.Query(ctx,
		`SELECT p.name, COALESCE(t.status, 'no tasks'), COUNT(t.id)
		 FROM projects p
		 LEFT JOIN tasks t ON t.project_id = p.id
		 WHERE p.org_id = $1
		 GROUP BY p.name, t.status
		 ORDER BY p.name`,
		orgID,
	)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	sb.WriteString("Projects (task counts by status):\n")
	count := 0
	for rows.Next() {
		var name, status string
		var n int
		if err := rows.Scan(&name, &status, &n); err != nil {
			return "", err
		}
		sb.WriteString(fmt.Sprintf("- %s: %d %s\n", name, n, status))
		count++
	}
	if count == 0 {
		return "There are no projects in this organization yet.\n", nil
	}

	// Detail: tasks that are not done yet.
	taskRows, err := pool.Query(ctx,
		`SELECT p.name, t.title, t.status, t.due_date, COALESCE(u.display_name, 'unassigned')
		 FROM tasks t
		 JOIN projects p ON p.id = t.project_id
		 LEFT JOIN users u ON u.id = t.assigned_to
		 WHERE t.org_id = $1 AND t.status <> 'done'
		 ORDER BY t.created_at DESC
		 LIMIT 20`,
		orgID,
	)
	if err != nil {
		return "", err
	}
	defer taskRows.Close()

	sb.WriteString("\nOpen tasks:\n")
	open := 0
	for taskRows.Next() {
		var project, title, status, assignee string
		var due *time.Time
		if err := taskRows.Scan(&project, &title, &status, &due, &assignee); err != nil {
			return "", err
		}
		dueText := "no due date"
		if due != nil {
			dueText = "due " + due.Format("2006-01-02")
		}
		sb.WriteString(fmt.Sprintf("- [%s] %s (status: %s, %s, assigned to: %s)\n",
			project, title, status, dueText, assignee))
		open++
	}
	if open == 0 {
		sb.WriteString("- none (all tasks are done)\n")
	}
	return sb.String(), nil
}

// ---------- RAG search (documents) ----------

type ragChunk struct {
	Filename   string  `json:"filename"`
	ChunkIndex int     `json:"chunk_index"`
	Content    string  `json:"content"`
	Similarity float64 `json:"similarity"`
}

func searchDocuments(ctx context.Context, authHeader, orgID, question string) ([]ragChunk, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"org_id": orgID, "question": question, "top_k": 3,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ragURL+"/api/rag/search", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader) // forward the caller's token

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("rag search returned %d: %s", resp.StatusCode, string(msg))
	}

	var out struct {
		Chunks []ragChunk `json:"chunks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Chunks, nil
}

// ---------- LLM (Ollama) ----------

func askOllama(ctx context.Context, prompt string) (string, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"model": ollamaModel, "prompt": prompt, "stream": false,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaURL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 240 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach Ollama at %s: %w", ollamaURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ollama returned %d: %s", resp.StatusCode, string(msg))
	}

	var out struct {
		Response string `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Response), nil
}

// ---------- Handler ----------

type chatRequest struct {
	OrgID    string `json:"org_id" binding:"required"`
	Question string `json:"question" binding:"required"`
}

func chatHandler(c *gin.Context) {
	var req chatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID := c.GetString("user_id")
	ctx := c.Request.Context()

	if !isOrgMember(ctx, userID, req.OrgID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "not a member of this org"})
		return
	}

	var sections []string
	usedTasks := false

	if wantsTaskData(req.Question) {
		taskCtx, err := buildTaskContext(ctx, req.OrgID)
		if err != nil {
			log.Printf("task context error: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load project and task data"})
			return
		}
		sections = append(sections, "PROJECT AND TASK DATA:\n"+taskCtx)
		usedTasks = true
	}

	chunks, err := searchDocuments(ctx, c.GetHeader("Authorization"), req.OrgID, req.Question)
	if err != nil {
		log.Printf("document search error: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "document search failed: " + err.Error()})
		return
	}
	if len(chunks) > 0 {
		var sb strings.Builder
		for _, ch := range chunks {
			sb.WriteString(fmt.Sprintf("[Source: %s]\n%s\n\n", ch.Filename, ch.Content))
		}
		sections = append(sections, "DOCUMENT EXCERPTS:\n"+sb.String())
	}

	if len(sections) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"answer":     "I don't have any project data or uploaded documents to answer that.",
			"used_tasks": false,
			"sources":    []ragChunk{},
		})
		return
	}

	prompt := "Answer the question using only the information below. " +
		"State specific facts (names, numbers, dates, statuses) directly and concisely. " +
		"If the information does not contain the answer, reply exactly: I don't know based on the available data.\n\n" +
		strings.Join(sections, "\n") +
		"\nQuestion: " + req.Question + "\n\nAnswer:"

	answer, err := askOllama(ctx, prompt)
	if err != nil {
		log.Printf("ollama error: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	sources := make([]gin.H, 0, len(chunks))
	for _, ch := range chunks {
		sources = append(sources, gin.H{
			"filename": ch.Filename, "chunk_index": ch.ChunkIndex, "similarity": ch.Similarity,
		})
	}
	c.JSON(http.StatusOK, gin.H{"answer": answer, "used_tasks": usedTasks, "sources": sources})
}

// ---------- main ----------

func main() {
	var err error
	pool, err = pgxpool.New(context.Background(), os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("failed to create db pool: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	log.Println("connected to database")

	r := gin.Default()
	r.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })

	api := r.Group("/api/chat")
	api.Use(requireAuth())
	api.POST("", chatHandler)

	port := getenv("PORT", "8080")
	log.Printf("chat service listening on :%s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
