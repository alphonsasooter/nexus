package main

import (
	"context"
	"log"
	"os"

	"github.com/gin-gonic/gin"

	"nexus/orgs/db"
	"nexus/orgs/handlers"
	"nexus/orgs/middleware"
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

	api := r.Group("/api/orgs")
	api.Use(middleware.RequireAuth()) // every org route requires a logged-in user
	{
		api.POST("", handlers.CreateOrg)
		api.GET("", handlers.ListMyOrgs)
		api.POST("/invite/accept", handlers.AcceptInvite)

		// Routes scoped to a specific org (:id) — role-gated per action.
		api.GET("/:id", middleware.RequireOrgRole("admin", "member", "viewer"), handlers.GetOrg)
		api.GET("/:id/members", middleware.RequireOrgRole("admin", "member", "viewer"), handlers.ListMembers)
		api.POST("/:id/invite", middleware.RequireOrgRole("admin"), handlers.InviteMember)
		api.PATCH("/:id/members/:userId/role", middleware.RequireOrgRole("admin"), handlers.UpdateMemberRole)
		api.DELETE("/:id/members/:userId", middleware.RequireOrgRole("admin"), handlers.RemoveMember)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("orgs service listening on :%s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
