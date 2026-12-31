package main

import (
	"context"
	"log"
	"os"

	"github.com/gin-gonic/gin"

	"nexus/auth/db"
	"nexus/auth/handlers"
	"nexus/auth/middleware"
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

	api := r.Group("/api/auth")
	{
		api.POST("/register", handlers.Register)
		api.POST("/login", handlers.Login)
		api.POST("/refresh", handlers.Refresh)

		protected := api.Group("/")
		protected.Use(middleware.RequireAuth())
		{
			protected.GET("/me", handlers.Me)
		}
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("auth service listening on :%s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
