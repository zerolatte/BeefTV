package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	localproject "infinite-canvas/backend/internal/project"
)

func registerProjectAssetGenerationRoutes(r *gin.RouterGroup, owners workspaceOwners, projects *localproject.Service) {
	base := "/projects/:id/asset-generation-batches"
	r.POST(base, func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		var req localproject.CreateAssetGenerationBatchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.CreateAssetGenerationBatch(user.ID, c.Param("id"), req)
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
	r.GET(base, func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		page, err := parsePositiveQueryInt(c.Query("page"), 1)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		size, err := parsePositiveQueryInt(c.Query("pageSize"), 10)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.ListAssetGenerationBatches(user.ID, c.Param("id"), page, size)
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
	r.GET(base+"/:batchId", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.AssetGenerationBatch(user.ID, c.Param("id"), c.Param("batchId"))
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
	r.POST(base+"/:batchId/confirm", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req localproject.ConfirmAssetGenerationBatchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.ConfirmAssetGenerationBatch(user.ID, c.Param("id"), c.Param("batchId"), req)
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
	r.POST(base+"/:batchId/requote", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.RequoteAssetGenerationBatch(user.ID, c.Param("id"), c.Param("batchId"))
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
	r.POST(base+"/:batchId/cancel", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.CancelAssetGenerationBatch(user.ID, c.Param("id"), c.Param("batchId"))
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, value)
	})
}

func failProjectAssetAction(c *gin.Context, err error) {
	if localproject.IsNotFound(err) {
		fail(c, http.StatusNotFound, errors.New("项目或资产记录不存在"))
		return
	}
	failService(c, err)
}
