package app

import (
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	localasset "infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

func TestGenerationDeliveryFairKeysetSweepRecoversOldPartialCorruptAndDoesNotStarve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "generation-sweep.db")
	_, db := newGenerationDeliveryService(t, path)
	now := time.Now()
	old := now.Add(-365 * 24 * time.Hour)
	for _, resource := range []model.Resource{
		{ID: "res-t3-0", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, CreatedAt: old, UpdatedAt: old},
		{ID: "res-t3-1", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, CreatedAt: old, UpdatedAt: old},
		{ID: "res-t4", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, CreatedAt: old, UpdatedAt: old},
		{ID: "res-t5", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, CreatedAt: now, UpdatedAt: now},
	} {
		if err := db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedSucceededTaskAt(t, db, "t1-permanent", `{"images":[{"url":"blob:https://local/old-1"}]}`, now)
	seedSucceededTaskAt(t, db, "t2-permanent", `{"images":[{"url":"blob:https://local/old-2"}]}`, now)
	seedSucceededTaskAt(t, db, "t3-partial", `{"images":[{"resourceId":"res-t3-0"},{"resourceId":"res-t3-1"}]}`, old)
	partial := localtask.CanonicalOutput{OutputIndex: 0, MediaType: "image", ResourceID: "res-t3-0", MaterializedAssetID: localtask.MaterializedAssetID("t3-partial", 0)}
	payload, err := localtask.EncodeOutputPayload(partial)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Result{ID: localtask.OutputResultID("t3-partial", 0), UserID: "user-1", TaskID: "t3-partial", Kind: localtask.ResultKindGenerationOutput, Payload: payload, CreatedAt: old}).Error; err != nil {
		t.Fatal(err)
	}
	seedSucceededTaskAt(t, db, "t4-corrupt", `{"images":[{"resourceId":"res-t4"}]}`, old)
	if err := db.Create(&model.Result{ID: localtask.OutputResultID("t4-corrupt", 0), UserID: "user-1", TaskID: "t4-corrupt", Kind: localtask.ResultKindGenerationOutput, Payload: "{", CreatedAt: old}).Error; err != nil {
		t.Fatal(err)
	}
	seedSucceededTaskAt(t, db, "t5-later", `{"images":[{"resourceId":"res-t5"}]}`, now)
	closeDB(t, db)

	svc, db := newGenerationDeliveryService(t, path)
	defer closeDB(t, db)
	if err := svc.RecoverIncompleteGenerationDeliveries(2); err != nil {
		t.Fatal(err)
	}
	if got := generationOutputCount(t, db, "t1-permanent"); got != 1 {
		t.Fatalf("tick1 t1 results = %d", got)
	}
	if got := generationOutputCount(t, db, "t2-permanent"); got != 1 {
		t.Fatalf("tick1 t2 results = %d", got)
	}
	if got := generationOutputCount(t, db, "t3-partial"); got != 1 {
		t.Fatalf("tick1 old partial scanned too early = %d", got)
	}
	if payload := generationOutputPayloads(t, db, "t4-corrupt"); len(payload) != 1 || payload[0] != "{" {
		t.Fatalf("tick1 corrupt payload = %#v", payload)
	}
	if got := generationOutputCount(t, db, "t5-later"); got != 0 {
		t.Fatalf("tick1 later task starved in = %d", got)
	}

	if err := svc.RecoverIncompleteGenerationDeliveries(2); err != nil {
		t.Fatal(err)
	}
	t3 := generationOutputsByIndex(t, svc, "t3-partial")
	if len(t3) != 2 || t3[0].MaterializedAssetID == "" || t3[1].MaterializedAssetID == "" || t3[0].ResourceID != "res-t3-0" || t3[1].ResourceID != "res-t3-1" {
		t.Fatalf("tick2 old partial = %#v", t3)
	}
	t4 := mustDecodeGenerationOutputs(t, svc, "t4-corrupt")
	if len(t4) != 1 || t4[0].MaterializedAssetID == "" || t4[0].ResourceID != "res-t4" {
		t.Fatalf("tick2 corrupt = %#v", t4)
	}
	if got := generationOutputCount(t, db, "t5-later"); got != 0 {
		t.Fatalf("tick2 later task still unreached = %d", got)
	}

	if err := svc.RecoverIncompleteGenerationDeliveries(2); err != nil {
		t.Fatal(err)
	}
	t5 := mustDecodeGenerationOutputs(t, svc, "t5-later")
	if len(t5) != 1 || t5[0].MaterializedAssetID == "" || t5[0].ResourceID != "res-t5" {
		t.Fatalf("tick3 later task = %#v", t5)
	}
	t1 := mustDecodeGenerationOutputs(t, svc, "t1-permanent")
	if t1[0].MaterializationErrorCode != localtask.MaterializeErrorUnsupportedShape {
		t.Fatalf("permanent t1 = %#v", t1)
	}
	if err := svc.RecoverIncompleteGenerationDeliveries(2); err != nil {
		t.Fatal(err)
	}
	if got := generationOutputCount(t, db, "t5-later"); got != 1 {
		t.Fatalf("wrap rewritten later task = %d", got)
	}
}

func TestGenerationDeliveryBindExistingRequiresOwnedReadyResource(t *testing.T) {
	svc, db := newGenerationDeliveryService(t, filepath.Join(t.TempDir(), "generation-bind-existing.db"))
	defer closeDB(t, db)
	now := time.Now()
	if err := db.Create(&model.Resource{ID: "res-pending-bind", UserID: "user-1", Kind: "image", Status: model.ResourceStatusPending, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	missingTask := seedBindExistingTask(t, db, "task-missing-res", "res-gone", now)
	if err := svc.DeliverSucceededTask(missingTask); err != nil {
		t.Fatal(err)
	}
	missing := mustDecodeGenerationOutputs(t, svc, missingTask.ID)
	if len(missing) != 1 || missing[0].MaterializedAssetID != "" || missing[0].MaterializationErrorCode != localtask.MaterializeErrorResourceMissing {
		t.Fatalf("missing resource bind = %#v", missing)
	}
	pendingTask := seedBindExistingTask(t, db, "task-pending-res", "res-pending-bind", now)
	if err := svc.DeliverSucceededTask(pendingTask); err != nil {
		t.Fatal(err)
	}
	pending := mustDecodeGenerationOutputs(t, svc, pendingTask.ID)
	if len(pending) != 1 || pending[0].MaterializedAssetID != "" || pending[0].MaterializationErrorCode != localtask.MaterializeErrorResourceNotReady {
		t.Fatalf("not-ready resource bind = %#v", pending)
	}
	got, err := svc.Task("user-1", missingTask.ID)
	if err != nil || got.ResultState == localtask.ResultStateReady || got.Outputs[0].MaterializedAssetID != "" {
		t.Fatalf("missing resource projected ready: %#v err=%v", got, err)
	}
}

func TestGenerationDeliveryBindExistingMissingVersionIsNotReady(t *testing.T) {
	svc, db := newGenerationDeliveryService(t, filepath.Join(t.TempDir(), "generation-bind-version.db"))
	defer closeDB(t, db)
	now := time.Now()
	if err := db.Create(&model.Resource{ID: "res-version-missing", UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	task := model.Task{
		ID: "task-missing-version", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"images":[{"resourceId":"res-version-missing"}]}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AssetRepresentation{ID: "repr-missing-version", TaskID: task.ID, AssetVersionID: "version-does-not-exist", ResourceID: "res-version-missing", MediaType: "image", Role: "output", CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeliverSucceededTask(task); err != nil {
		t.Fatal(err)
	}
	stored := mustDecodeGenerationOutputs(t, svc, task.ID)
	if len(stored) != 1 || stored[0].MaterializedAssetID != "" || stored[0].MaterializationErrorCode != localtask.MaterializeErrorPersistFailed {
		t.Fatalf("missing version bind = %#v", stored)
	}
}

func TestGenerationDeliveryRecoversFailedAndPendingResourceSameIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "generation-media-retry.db")
	dataDir := t.TempDir()
	svc, db := newGenerationDeliveryMediaService(t, path, dataDir)
	now := time.Now()
	failedTask := model.Task{
		ID: "task-media-failed", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"images":[{"url":"` + tinyPNGDataURL + `"}]}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&failedTask).Error; err != nil {
		t.Fatal(err)
	}
	failedSeed := seedLeftoverGenerationArtifact(t, svc, "res-media-failed", "user-1", failedTask.ID+":0", model.ResourceStatusFailed, tinyPNGDataURL)
	if err := svc.RecoverIncompleteGenerationDeliveries(8); err != nil {
		t.Fatal(err)
	}
	failedStored := mustDecodeGenerationOutputs(t, svc, failedTask.ID)
	if len(failedStored) != 1 || failedStored[0].ResourceID != failedSeed.ID || failedStored[0].MaterializedAssetID == "" {
		t.Fatalf("failed recovery = %#v want %s", failedStored, failedSeed.ID)
	}
	failedResource, err := svc.repo.Resource(failedSeed.ID)
	if err != nil || failedResource.Status != model.ResourceStatusReady || !generationArtifactPresent(t, svc, failedResource) {
		t.Fatalf("failed resource = %#v err=%v", failedResource, err)
	}

	pendingTask := model.Task{
		ID: "task-media-pending", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"images":[{"url":"` + tinyPNGDataURL + `"}]}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&pendingTask).Error; err != nil {
		t.Fatal(err)
	}
	pendingSeed := seedLeftoverGenerationArtifact(t, svc, "res-media-pending", "user-1", pendingTask.ID+":0", model.ResourceStatusPending, tinyPNGDataURL)
	day := time.Now().UTC().Format("2006-01-02")
	usageBefore, err := svc.repo.DailyUploadBytes("user-1", day)
	if err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)

	reopened, db := newGenerationDeliveryMediaService(t, path, dataDir)
	defer closeDB(t, db)
	if err := reopened.RecoverIncompleteGenerationDeliveries(8); err != nil {
		t.Fatal(err)
	}
	pendingStored := mustDecodeGenerationOutputs(t, reopened, pendingTask.ID)
	if len(pendingStored) != 1 || pendingStored[0].ResourceID != pendingSeed.ID || pendingStored[0].MaterializedAssetID == "" {
		t.Fatalf("pending reopen = %#v want %s", pendingStored, pendingSeed.ID)
	}
	pendingResource, err := reopened.repo.Resource(pendingSeed.ID)
	if err != nil || pendingResource.Status != model.ResourceStatusReady || !generationArtifactPresent(t, reopened, pendingResource) {
		t.Fatalf("pending resource = %#v err=%v", pendingResource, err)
	}
	usageAfter, err := reopened.repo.DailyUploadBytes("user-1", day)
	if err != nil {
		t.Fatal(err)
	}
	if usageAfter != usageBefore {
		t.Fatalf("pending promote consumed extra quota: before=%d after=%d", usageBefore, usageAfter)
	}
}

func TestGenerationDeliveryReadyReplayRepairsMissingLocalArtifact(t *testing.T) {
	svc, db := newGenerationDeliveryMediaService(t, filepath.Join(t.TempDir(), "generation-ready-missing.db"), t.TempDir())
	defer closeDB(t, db)
	now := time.Now()
	task := model.Task{
		ID: "task-ready-missing", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"images":[{"url":"` + tinyPNGDataURL + `"}]}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	adapter := generationDeliveryMediaAdapter{service: svc}
	first, err := adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, task.ID+":0")
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != model.ResourceStatusReady || !generationArtifactPresent(t, svc, first) {
		t.Fatalf("first persist = %#v", first)
	}
	if err := localasset.NewFileStore(svc.dataDir).Delete(first.ObjectKey); err != nil {
		t.Fatal(err)
	}
	if generationArtifactPresent(t, svc, first) {
		t.Fatal("deleted artifact still present")
	}
	replay, err := adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, task.ID+":0")
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != first.ID || replay.Status != model.ResourceStatusReady {
		t.Fatalf("ready replay = %#v want %s", replay, first.ID)
	}
	if !generationArtifactPresent(t, svc, replay) {
		t.Fatal("ready replay invented success without a local file")
	}
	if err := svc.RecoverIncompleteGenerationDeliveries(8); err != nil {
		t.Fatal(err)
	}
	stored := mustDecodeGenerationOutputs(t, svc, task.ID)
	if len(stored) != 1 || stored[0].ResourceID != first.ID || stored[0].MaterializedAssetID == "" {
		t.Fatalf("ready missing delivery = %#v", stored)
	}
	var resources int64
	if err := db.Model(&model.Resource{}).Count(&resources).Error; err != nil || resources != 1 {
		t.Fatalf("ready replay created extra resources = %d err=%v", resources, err)
	}
}

func TestGenerationDeliveryConcurrentFailedRetryKeepsOneResource(t *testing.T) {
	svc, db := newGenerationDeliveryMediaService(t, filepath.Join(t.TempDir(), "generation-media-concurrent.db"), t.TempDir())
	defer closeDB(t, db)
	now := time.Now()
	task := model.Task{
		ID: "task-media-concurrent", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded,
		ResultJSON: `{"images":[{"url":"` + tinyPNGDataURL + `"}]}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	adapter := generationDeliveryMediaAdapter{service: svc}
	seed, err := adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, task.ID+":0")
	if err != nil {
		t.Fatal(err)
	}
	seed.Status = model.ResourceStatusFailed
	if err := svc.repo.SaveResource(seed); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, task.ID+":0")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	resource, err := svc.repo.Resource(seed.ID)
	if err != nil || resource.Status != model.ResourceStatusReady || !generationArtifactPresent(t, svc, resource) {
		t.Fatalf("concurrent retry = %#v err=%v", resource, err)
	}
	var resources int64
	if err := db.Model(&model.Resource{}).Count(&resources).Error; err != nil || resources != 1 {
		t.Fatalf("concurrent retry resources = %d err=%v", resources, err)
	}
}

func TestPersistRemoteArtifactRejectsForeignCaller(t *testing.T) {
	svc, db := newGenerationDeliveryMediaService(t, filepath.Join(t.TempDir(), "generation-foreign.db"), t.TempDir())
	defer closeDB(t, db)
	adapter := generationDeliveryMediaAdapter{service: svc}
	task := model.Task{ID: "task-foreign", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	identity := task.ID + ":0"
	first, err := adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, identity)
	if err != nil {
		t.Fatal(err)
	}
	second, err := adapter.PersistRemoteArtifact("user-2", "image", tinyPNGDataURL, identity)
	if err == nil || second != nil {
		t.Fatalf("其他账号使用原任务身份应被拒绝：resource=%#v err=%v", second, err)
	}
	owned, err := svc.repo.Resource(first.ID)
	if err != nil || owned.UserID != "user-1" || owned.Status != model.ResourceStatusReady {
		t.Fatalf("owner row mutated: %#v err=%v", owned, err)
	}
	var count int64
	if err := db.Model(&model.Resource{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("越权调用不应创建额外资源：count=%d err=%v", count, err)
	}
}

func TestPersistRemoteArtifactConcurrentFirstPersistKeepsOneResource(t *testing.T) {
	svc, db := newGenerationDeliveryMediaService(t, filepath.Join(t.TempDir(), "generation-first-concurrent.db"), t.TempDir())
	defer closeDB(t, db)
	adapter := generationDeliveryMediaAdapter{service: svc}
	task := model.Task{ID: "task-first-concurrent", UserID: "user-1", Type: "canvas_image", Status: model.TaskStatusSucceeded}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	identity := task.ID + ":0"
	var wg sync.WaitGroup
	results := make([]*model.Resource, 2)
	errs := make([]error, 2)
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = adapter.PersistRemoteArtifact("user-1", "image", tinyPNGDataURL, identity)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", i, err)
		}
	}
	if results[0] == nil || results[1] == nil || results[0].ID != results[1].ID {
		t.Fatalf("concurrent persist = %#v %#v", results[0], results[1])
	}
	var resources int64
	if err := db.Model(&model.Resource{}).Count(&resources).Error; err != nil || resources != 1 {
		t.Fatalf("resources = %d err=%v", resources, err)
	}
	if !generationArtifactPresent(t, svc, results[0]) {
		t.Fatal("concurrent persist missing local file")
	}
}

func TestCanonicalOutputJSONRoundTripMatchesFrontendContract(t *testing.T) {
	output := localtask.BindOutput(localtask.CanonicalOutput{OutputIndex: 0, MediaType: "image", ResourceID: "res-1"}, "task-1", localtask.TargetBinding{NodeID: "node-1"})
	output.MaterializedAssetID = localtask.MaterializedAssetID("task-1", 0)
	raw, err := json.Marshal(modelTaskOutputs([]localtask.CanonicalOutput{output}))
	if err != nil {
		t.Fatal(err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || decoded[0]["outputIndex"] != float64(0) || decoded[0]["materializedAssetId"] != output.MaterializedAssetID {
		t.Fatalf("json = %s", raw)
	}
}
