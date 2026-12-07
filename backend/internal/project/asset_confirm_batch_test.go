package project

import (
	"fmt"
	"testing"
	"time"

	"infinite-canvas/backend/internal/model"
)

func TestConfirmAssetBatchPartialFailureAndReplay(t *testing.T) {
	svc, db := newTestService(t, nil)
	seedProject(t, db, model.Project{ID: "project", UserID: "user-1", Name: "资产测试"})
	seedProject(t, db, model.Project{ID: "foreign", UserID: "other", Name: "其他项目"})
	candidates := []model.ProjectAssetCandidate{
		{ID: "scene", ProjectID: "project", Name: "雨夜街道", Category: model.AssetCategoryEnvironment, Status: "pending_confirmation", DetailsJSON: `{"description":"雨夜城市道路"}`},
		{ID: "prop", ProjectID: "project", Name: "旧信封", Category: model.AssetCategoryProp, Status: "pending_confirmation", DetailsJSON: `{"appearance":"泛黄纸质信封"}`},
		{ID: "foreign-candidate", ProjectID: "foreign", Name: "其他信封", Category: model.AssetCategoryProp, Status: "pending_confirmation", DetailsJSON: `{}`},
	}
	if err := db.Create(&candidates).Error; err != nil {
		t.Fatal(err)
	}
	req := ConfirmAssetBatchRequest{Selection: AssetSelection{Mode: "ids", IDs: []string{"scene", "foreign-candidate", "prop", "scene"}}}
	result, err := svc.ConfirmProjectAssetBatch("user-1", "project", req)
	if err != nil || result.ConfirmedCount != 2 || result.FailedCount != 1 || len(result.Results) != 3 {
		t.Fatalf("首轮确认结果错误：%+v，%v", result, err)
	}
	if result.Results[1].Reason != "asset_candidate_not_found" {
		t.Fatalf("越项目选择未隔离：%+v", result.Results[1])
	}
	replay, err := svc.ConfirmProjectAssetBatch("user-1", "project", req)
	if err != nil || replay.ConfirmedCount != 0 || replay.AlreadyConfirmedCount != 2 || replay.FailedCount != 1 {
		t.Fatalf("重放重复创建资产：%+v，%v", replay, err)
	}
	if result.Results[0].AssetID != replay.Results[0].AssetID || result.Results[2].AssetID != replay.Results[2].AssetID {
		t.Fatal("重放没有返回原资产")
	}
	var count int64
	if err := db.Model(&model.Asset{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("正式资产数量错误：%d，%v", count, err)
	}
	if _, err := svc.ConfirmProjectAssetCandidate("user-1", "project", "scene", ConfirmProjectAssetCandidateRequest{AssetID: "other-target"}); err == nil {
		t.Fatal("已确认候选接受了不同归并目标")
	}
	if _, err := svc.ConfirmProjectAssetBatch("other", "project", req); err == nil {
		t.Fatal("非所有者可以批量确认")
	}
}

func TestConfirmAssetBatchAllFilteredBeyondPageAndFacets(t *testing.T) {
	svc, db := newTestService(t, nil)
	seedProject(t, db, model.Project{ID: "project", UserID: "user-1", Name: "资产测试"})
	for index := 0; index < 30; index++ {
		candidate := model.ProjectAssetCandidate{ID: fmt.Sprintf("prop-%02d", index), ProjectID: "project", Name: fmt.Sprintf("信封 %02d", index), Category: model.AssetCategoryProp, Status: "pending_confirmation", DetailsJSON: `{}`, CreatedAt: time.Now()}
		if err := db.Create(&candidate).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.ProjectAssetCandidate{ID: "scene", ProjectID: "project", Name: "信封工厂", Category: model.AssetCategoryEnvironment, Status: "pending_confirmation", DetailsJSON: `{}`}).Error; err != nil {
		t.Fatal(err)
	}
	page, err := svc.ProjectAssetCandidatesPage("user-1", "project", 1, 24, "", "pending_confirmation", "prop", "信封")
	if err != nil || len(page.Candidates) != 24 || page.Total != 30 || page.CategoryCounts["prop"] != 30 || page.CategoryCounts["environment"] != 1 {
		t.Fatalf("分页或分类统计错误：%+v，%v", page, err)
	}
	result, err := svc.ConfirmProjectAssetBatch("user-1", "project", ConfirmAssetBatchRequest{Selection: AssetSelection{
		Mode: "filter", Filter: AssetSelectionFilter{Category: "prop", Query: "信封"}, ExcludedIDs: []string{"prop-00"},
	}})
	if err != nil || result.ConfirmedCount != 29 || result.FailedCount != 0 {
		t.Fatalf("未按服务端全筛选确认：%+v，%v", result, err)
	}
	remaining, err := svc.ProjectAssetCandidatesPage("user-1", "project", 1, 24, "", "pending_confirmation", "", "")
	if err != nil || remaining.Total != 2 || remaining.CategoryCounts["prop"] != 1 || remaining.CategoryCounts["environment"] != 1 {
		t.Fatalf("排除项或其他分类受影响：%+v，%v", remaining, err)
	}
}

func TestResolveAssetSelectionFiltersOwnershipAndEmptyLists(t *testing.T) {
	svc, db := newTestService(t, nil)
	seedProject(t, db, model.Project{ID: "project", UserID: "user-1", Name: "资产测试"})
	for index := 0; index < 45; index++ {
		id := fmt.Sprintf("asset-%02d", index)
		if err := db.Create(&model.Asset{ID: id, UserID: "user-1", Title: "信封", Kind: "text", Category: model.AssetCategoryProp}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ProjectAssetLink{ID: id, AssetID: id, ProjectID: "project", FolderID: "folder"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	folderID := "folder"
	assets, err := svc.ResolveAssetSelection("user-1", "project", AssetSelection{Mode: "filter", IDs: []string{}, Filter: AssetSelectionFilter{Category: "prop", FolderID: &folderID, Query: "信封"}, ExcludedIDs: []string{"asset-00"}})
	if err != nil || len(assets) != 44 {
		t.Fatalf("跨页选择失败：%d，%v", len(assets), err)
	}
	for _, selection := range []AssetSelection{
		{Mode: "ids", IDs: []string{}},
		{Mode: "ids", IDs: []string{"asset-01", "missing"}},
		{Mode: "filter", IDs: []string{"asset-01"}},
		{Mode: "filter", Filter: AssetSelectionFilter{Category: "unsupported"}},
	} {
		if _, err := svc.ResolveAssetSelection("user-1", "project", selection); err == nil {
			t.Fatalf("非法选择被接受：%+v", selection)
		}
	}
	if _, err := svc.ResolveAssetSelection("other", "project", AssetSelection{Mode: "filter"}); err == nil {
		t.Fatal("其他用户读取了选中资产")
	}
}

func TestAssetCandidateSelectionSnapshotDoesNotIncludeLaterCandidates(t *testing.T) {
	svc, db := newTestService(t, nil)
	seedProject(t, db, model.Project{ID: "project", UserID: "user-1", Name: "资产测试"})
	first := model.ProjectAssetCandidate{ID: "first", ProjectID: "project", Name: "第一项", Category: model.AssetCategoryProp, Status: "pending_confirmation", DetailsJSON: `{}`}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	ids, err := svc.ResolveAssetCandidateSelection("user-1", "project", AssetSelection{Mode: "filter"})
	if err != nil || len(ids) != 1 {
		t.Fatalf("冻结范围失败：%v %v", ids, err)
	}
	second := model.ProjectAssetCandidate{ID: "later", ProjectID: "project", Name: "后来新增", Category: model.AssetCategoryProp, Status: "pending_confirmation", DetailsJSON: `{}`}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	request := ConfirmAssetBatchRequest{Selection: AssetSelection{Mode: "ids", IDs: ids}}
	if result, err := svc.ConfirmProjectAssetBatch("user-1", "project", request); err != nil || result.ConfirmedCount != 1 {
		t.Fatalf("固定范围确认失败：%+v %v", result, err)
	}
	if result, err := svc.ConfirmProjectAssetBatch("user-1", "project", request); err != nil || result.AlreadyConfirmedCount != 1 {
		t.Fatalf("固定范围重放失败：%+v %v", result, err)
	}
	stored, err := svc.repo.ProjectAssetCandidate("project", "later")
	if err != nil || stored.Status != "pending_confirmation" {
		t.Fatal("新候选被原确认的重试意外处理")
	}
}
