package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	localproject "infinite-canvas/backend/internal/project"
	localtask "infinite-canvas/backend/internal/task"
	"net/http"
)

func registerProjectProductionRoutes(r *gin.RouterGroup, owners workspaceOwners, projects *localproject.Service, reads projectReads) {
	registerProjectAssetVersionRoutes(r, owners, projects)
	r.GET("/projects/:id/assets/:assetId/versions", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		versions, err := projects.ProductionAssetVersions(user.ID, c.Param("id"), c.Param("assetId"))
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		asset, err := projects.ProjectAssetDetail(user.ID, c.Param("id"), c.Param("assetId"))
		if err != nil {
			failProjectAssetAction(c, err)
			return
		}
		ok(c, gin.H{"versions": versions, "asset": asset})
	})
	r.POST("/projects/:id/units/:unitId/duplicate", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		unit, err := projects.CopyProductionUnit(user.ID, c.Param("id"), c.Param("unitId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"unit": unit})
	})
	r.POST("/projects/:id/shots/:shotId/apply-style", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			ShotRevisionID string `json:"shotRevisionId"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := projects.ApplyShotProjectStyle(user.ID, c.Param("id"), c.Param("shotId"), req.ShotRevisionID); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"applied": true})
	})
	r.POST("/projects/:id/shots/:shotId/candidates/:type", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		var req localproject.UploadCandidateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.RegisterUploadedCandidate(user.ID, c.Param("id"), c.Param("shotId"), c.Param("type"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.POST("/projects/:id/units/:unitId/deliveries/:deliveryId/retry", func(c *gin.Context) {
		provider, supported := reads.(interface{ TaskService() *localtask.Service })
		if !supported {
			fail(c, http.StatusServiceUnavailable, errors.New("交付服务不可用"))
			return
		}
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.RetryDelivery(user.ID, c.Param("id"), c.Param("unitId"), c.Param("deliveryId"), provider.TaskService())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.POST("/projects/:id/units/:unitId/production-command", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
		var req localtask.CreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.FreezeProductionCommand(user.ID, c.Param("id"), c.Param("unitId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.POST("/projects/:id/units/:unitId/generation-batches", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		var req localproject.CreateBatchRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.CreateProductionBatch(user.ID, c.Param("id"), c.Param("unitId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.GET("/projects/:id/units/:unitId/generation-batches", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.ListProductionBatches(user.ID, c.Param("id"), c.Param("unitId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"batches": value})
	})
	r.POST("/projects/:id/units/:unitId/sync-outputs", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		if err := projects.SyncProductionOutputs(user.ID, c.Param("id"), c.Param("unitId")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"synced": true})
	})
	r.POST("/projects/:id/units/:unitId/deliveries", func(c *gin.Context) {
		tasks, supported := reads.(localproject.DeliveryTaskCreator)
		if !supported {
			fail(c, http.StatusServiceUnavailable, errors.New("交付服务不可用"))
			return
		}
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		var req localproject.CreateDeliveryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.CreateDelivery(user.ID, c.Param("id"), c.Param("unitId"), req, tasks)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.GET("/projects/:id/units/:unitId/deliveries", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.ListDeliveries(user.ID, c.Param("id"), c.Param("unitId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deliveries": value})
	})
	r.PUT("/projects/:id/shots/:shotId/approval/:type", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		var req localproject.ApproveShotRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.ApproveShot(user.ID, c.Param("id"), c.Param("shotId"), c.Param("type"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.GET("/projects/:id/units/:unitId/timeline", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := projects.GetUnitTimeline(user.ID, c.Param("id"), c.Param("unitId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
	r.PUT("/projects/:id/units/:unitId/timeline", func(c *gin.Context) {
		user, err := currentUser(c, owners)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
		var req localproject.SaveTimelineRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := projects.SaveUnitTimeline(user.ID, c.Param("id"), c.Param("unitId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})
}
