package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	localproject "infinite-canvas/backend/internal/project"
)

func registerProjectAssetVersionRoutes(r *gin.RouterGroup, owners workspaceOwners, projects *localproject.Service) {
	r.POST("/projects/:id/assets/:assetId/versions/:versionId/adopt", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req localproject.AdoptAssetVersionRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		asset, err := projects.AdoptAssetVersion(user.ID, c.Param("id"), c.Param("assetId"), c.Param("versionId"), req)
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
}
