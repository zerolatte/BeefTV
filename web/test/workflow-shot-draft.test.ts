import { expect, test } from "bun:test";
import { acknowledgeShotDraft, refreshShotDraft, shotEditorValues, shotRevisionInput, type ShotEditorDraft } from "@/pages/projects/detail/workflow-shot-draft";
import type { ProjectShot, ShotRevision } from "@/services/api/projects";

const shot = { id: "shot-1", title: "镜头01", description: "旧画面", durationMs: 3000 } as ProjectShot;
const revision = { id: "revision-1", plotDescription: "旧画面", action: "", videoPrompt: "", durationMs: 3000 } as ShotRevision;
const serverValues = shotEditorValues(shot, revision, 0);
const scope = "project-1:unit-1:shot-1";
const references = [{ assetId: "character-1", kind: "character" as const, label: "角色1", title: "林雨" }];

test("编辑后绑定资产并刷新，保留名称、提示词、动作和20秒制片时长", () => {
    const local: ShotEditorDraft = { scope, dirty: true, values: { ...serverValues, title: "研究院门口", videoPrompt: "林雨走入研究院", action: "抬头观察门牌", durationSeconds: 20 } };
    const refreshed = refreshShotDraft(local, scope, serverValues, references, true);
    expect(refreshed.dirty).toBe(true);
    expect(refreshed.values).toMatchObject({ title: "研究院门口", action: "抬头观察门牌", durationSeconds: 20 });
    expect(refreshed.values.videoPrompt).toContain("林雨走入研究院");
    expect(refreshed.values.videoPrompt).toContain("@[asset:character-1]");
    const nextRefresh = refreshShotDraft(refreshed, scope, serverValues, [...references], true);
    expect(nextRefresh).toEqual(refreshed);
    expect(nextRefresh.values.videoPrompt?.match(/@\[asset:character-1\]/g)).toHaveLength(1);
    expect(shotRevisionInput(nextRefresh.values).durationMs).toBe(20000);
});

test("资产绑定失败或普通任务刷新不清理草稿；无草稿时读取服务端新修订", () => {
    const draft: ShotEditorDraft = { scope, dirty: true, values: { ...serverValues, title: "尚未保存" } };
    expect(refreshShotDraft(draft, scope, serverValues, [], true)).toEqual(draft);
    const saved = acknowledgeShotDraft(draft, { scope, values: draft.values });
    const updatedValues = { ...serverValues, title: "服务端最新", durationSeconds: 90 };
    expect(refreshShotDraft(saved, scope, updatedValues, [], true)).toEqual({ scope, dirty: false, values: updatedValues });
});

test("确认切换镜头后载入新镜头，旧保存回执不得清除新草稿", () => {
    const previous: ShotEditorDraft = { scope, dirty: true, values: { ...serverValues, title: "旧镜头修改" } };
    const nextScope = "project-1:unit-2:shot-2";
    const next = refreshShotDraft(previous, nextScope, { ...serverValues, title: "第二集镜头" }, [], true);
    expect(next.values.title).toBe("第二集镜头");
    expect(next.dirty).toBe(false);
    const editing = { ...next, dirty: true, values: { ...next.values, action: "新镜头动作" } };
    expect(acknowledgeShotDraft(editing, previous)).toBe(editing);
});

test("保存期间继续编辑，旧保存回执保留新增修改", () => {
    const submitted: ShotEditorDraft = { scope, dirty: true, values: { ...serverValues, videoPrompt: "第一次提交" } };
    const edited = { ...submitted, values: { ...submitted.values, videoPrompt: "提交后继续编辑" } };
    expect(acknowledgeShotDraft(edited, submitted)).toBe(edited);
    expect(acknowledgeShotDraft(submitted, submitted).dirty).toBe(false);
});

test("制片时长读取和保存不受模型的15秒默认上限影响", () => {
    for (const durationMs of [20000, 90000, 120000]) {
        const values = shotEditorValues({ ...shot, durationMs }, { ...revision, durationMs }, 0);
        expect(values.durationSeconds).toBe(durationMs / 1000);
        expect(shotRevisionInput(values).durationMs).toBe(durationMs);
    }
});
