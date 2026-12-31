package main

import (
	"context"
	"log"
	"os"

	"github.com/gin-gonic/gin"

	"nexus/tasks/db"
	"nexus/tasks/handlers"
	"nexus/tasks/middleware"
)

func main() {
	if err := db.Connect(context.Background()); err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	log.Println("connected to database")

	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	api := r.Group("/api/tasks")
	api.Use(middleware.RequireAuth())
	{
		api.POST("/projects", handlers.CreateProject)
		api.GET("/projects", handlers.ListProjects)
		api.GET("/projects/:id", handlers.GetProject)
		api.POST("/projects/:id/tasks", handlers.CreateTask)
		api.GET("/projects/:id/tasks", handlers.ListTasks)

		api.GET("/:id", handlers.GetTask)
		api.PATCH("/:id", handlers.UpdateTask)
		api.DELETE("/:id", handlers.DeleteTask)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("tasks service listening on :%s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
