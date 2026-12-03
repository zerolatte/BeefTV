package project

import (
	"errors"
	"testing"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

func TestProjectNameConflictIsScopedAndPreservesExistingProject(t *testing.T) {
	svc, db := newTestService(t, &recordingWorkflows{})
	request := CreateProjectRequest{Name: " 午夜便利店 ", Type: "short-drama", SourceType: "blank"}
	first, err := svc.CreateProject("owner-a", request)
	if err != nil {
		t.Fatal(err)
	}
	assertConflict := func(err error) {
		t.Helper()
		var failure *kernel.AppError
		if !errors.As(err, &failure) || failure.Status != 409 || failure.Reason != "project_name_conflict" {
			t.Fatalf("重名未返回明确冲突: %v", err)
		}
	}
	_, err = svc.CreateProject("owner-a", request)
	assertConflict(err)
	if _, err := svc.CreateProject("owner-b", request); err != nil {
		t.Fatalf("其他账号同名不应冲突: %v", err)
	}
	second, err := svc.CreateProject("owner-a", CreateProjectRequest{Name: "另一个故事"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.UpdateProject("owner-a", second.ID, UpdateProjectRequest{Name: first.Name})
	assertConflict(err)
	stored, err := svc.Owned("owner-a", second.ID)
	if err != nil || stored.Name != second.Name || stored.Revision != second.Revision {
		t.Fatalf("冲突修改了原项目: %+v %v", stored, err)
	}
	if _, err := svc.DuplicateProject("owner-a", first.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.DuplicateProject("owner-a", first.ID)
	assertConflict(err)
	var projects, workflows int64
	db.Model(&model.Project{}).Count(&projects)
	db.Model(&model.WorkflowInstance{}).Count(&workflows)
	if projects != 4 || workflows != 3 {
		t.Fatalf("失败事务残留数据: projects=%d workflows=%d", projects, workflows)
	}
}
