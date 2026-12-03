import { afterEach, describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { createChapterStoryboardPreview, type PendingChapterStoryboard } from "@/pages/projects/detail/chapter-storyboard-preview";
import { ChapterStoryboardPreviewContent, isStoryboardPreviewConflict } from "@/pages/projects/detail/chapter-storyboard-preview-modal";
import { apiClient, ApiError } from "@/services/api/request";
import type { ProjectDetail } from "@/services/api/projects";
import type { StoryboardRow } from "@/types/canvas";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => { apiClient.defaults.adapter = originalAdapter; });

describe("章节拆镜预览后确认写入", () => {
    test("收到结果和打开预览都不写入，关闭后原结果仍可再次预览", async () => {
        const requests = captureWrites();
        const pending = generatedResult();
        const first = createChapterStoryboardPreview(detail(), pending);
        expect(requests).toHaveLength(0);
        expect(first.dismiss()).toBe(true);
        expect(await first.confirm()).toBeNull();
        expect(requests).toHaveLength(0);
        expect(pending.rows).toHaveLength(1);
        const reopened = createChapterStoryboardPreview(detail(), pending);
        expect(reopened.snapshot.sourceTaskId).toBe(pending.taskId);
        expect(await reopened.confirm()).toBe(1);
        expect(requests).toHaveLength(1);
    });

    test("明确确认后使用原任务和冻结的修订、镜头、正文及固定资产版本", async () => {
        const requests = captureWrites();
        const project = detail();
        const pending = generatedResult();
        const preview = createChapterStoryboardPreview(project, pending);
        project.project.revision = 9;
        project.shots[0].id = "later-shot";
        project.assets[0].primaryVersionId = "asset-version-2";
        pending.rows[0].plotDescription = "后来修改的画面";
        expect(await preview.confirm()).toBe(1);
        expect(requests[0]).toMatchObject({
            method: "put",
            url: "/projects/project-1/units/chapter-1/shots",
            body: {
                expectedRevision: 3,
                expectedShotIds: ["shot-1"],
                sourceTaskId: "task-generated",
                shots: [{ description: "林默走进旧屋", assetVersionIds: ["asset-version-1"] }],
            },
        });
        expect(await preview.confirm()).toBeNull();
        expect(requests).toHaveLength(1);
    });

    test("提交期间重复确认不新增请求，也不会提前关闭预览", async () => {
        let release!: () => void;
        const gate = new Promise<void>((resolve) => { release = resolve; });
        const requests = captureWrites(async () => { await gate; });
        const preview = createChapterStoryboardPreview(detail(), generatedResult());
        const pending = preview.confirm();
        expect(await preview.confirm()).toBeNull();
        expect(preview.dismiss()).toBe(false);
        release();
        expect(await pending).toBe(1);
        expect(requests).toHaveLength(1);
    });

    test("写入失败保留原任务结果与完整错误，重试保持相同请求", async () => {
        const failure = new ApiError("引用来源：镜头01 的视频定稿\n当前剪辑使用该镜头，无法覆盖。", { status: 409, reason: "production_referenced" });
        let attempts = 0;
        const requests = captureWrites(async () => { if (++attempts === 1) throw failure; });
        const preview = createChapterStoryboardPreview(detail(), generatedResult());
        await expect(preview.confirm()).rejects.toBe(failure);
        const content = renderToStaticMarkup(<ChapterStoryboardPreviewContent preview={preview} error={failure} />);
        expect(content).toContain('role="alert"');
        expect(content).toContain(failure.message);
        expect(content).toContain("林默走进旧屋");
        expect(await preview.confirm()).toBe(1);
        expect(requests[1]).toEqual(requests[0]);
    });

    test("版本冲突只在明确重新打开预览时采用新的修订", () => {
        const project = detail();
        const pending = generatedResult();
        const preview = createChapterStoryboardPreview(project, pending);
        project.project.revision = 4;
        project.shots[0].id = "shot-2";
        const failure = new ApiError("本章分镜已发生变化", { status: 409, reason: "project_unit_shots_changed" });
        expect(isStoryboardPreviewConflict(failure)).toBe(true);
        expect(isStoryboardPreviewConflict(new ApiError("其他冲突", { status: 409, reason: "production_referenced" }))).toBe(false);
        expect(preview.snapshot.expectedRevision).toBe(3);
        expect(preview.snapshot.expectedShotIds).toEqual(["shot-1"]);
        expect(renderToStaticMarkup(<ChapterStoryboardPreviewContent preview={preview} error={failure} />)).toContain("关闭预览，重新核对");
        preview.dismiss();
        const reopened = createChapterStoryboardPreview(project, pending);
        expect(reopened.snapshot.expectedRevision).toBe(4);
        expect(reopened.snapshot.expectedShotIds).toEqual(["shot-2"]);
        expect(reopened.snapshot.sourceTaskId).toBe(preview.snapshot.sourceTaskId);
    });

    test("逐镜预览显示实际写入的正文、对白、镜头参数和提示词", () => {
        const preview = createChapterStoryboardPreview(detail(), generatedResult());
        const content = renderToStaticMarkup(<ChapterStoryboardPreviewContent preview={preview} />);
        for (const text of ["镜头01", "林默走进旧屋", "有人吗？", "中景", "缓慢推进", "旧屋里的林默", "林默推门进入", "当前 1 个镜头", "确认后才会写入", "林默"]) {
            expect(content).toContain(text);
        }
        expect(content).toContain("不能覆盖，请复制为新集处理");
    });

    test("其他项目或不存在章节的迟到结果不能创建当前预览", () => {
        const project = detail();
        expect(() => createChapterStoryboardPreview(project, { ...generatedResult(), projectId: "other-project" })).toThrow("不匹配");
        expect(() => createChapterStoryboardPreview(project, { ...generatedResult(), chapterId: "other-chapter" })).toThrow("不匹配");
        expect(() => createChapterStoryboardPreview(project, { ...generatedResult(), taskId: "" })).toThrow("不匹配");
    });
});

function captureWrites(beforeResponse?: () => Promise<void>) {
    const requests: { method?: string; url?: string; body: unknown }[] = [];
    apiClient.defaults.adapter = async (config) => {
        requests.push({ method: config.method, url: config.url, body: JSON.parse(config.data) });
        await beforeResponse?.();
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { shots: [] }, msg: "", reason: "" } };
    };
    return requests;
}

function generatedResult(): PendingChapterStoryboard {
    const row: StoryboardRow = {
        id: "row-1", shotNumber: 1, durationSeconds: 5, plotDescription: "林默走进旧屋", dialogue: "有人吗？",
        characters: [{ characterName: "林默", characterAssetId: "asset-1", characterVersionId: "character-version-1" }],
        narrativeIntent: "建立悬念", viewerPOV: "主观", performanceBlocking: "推门", shotSize: "中景", emotion: "警惕",
        lightingAndAtmosphere: "昏暗", audioEffects: "脚步声", camera: "平视", motion: "缓慢推进", timeBeats: "0-5秒推门",
        imageGenerationPrompt: "旧屋里的林默", videoMotionPrompt: "林默推门进入", mustHave: [], optionalDetails: [],
        continuityOut: "林默停在门边", negativePrompt: "画面文字", assetBindings: [],
    };
    return { projectId: "project-1", chapterId: "chapter-1", taskId: "task-generated", rows: [row] };
}

function detail(): ProjectDetail {
    return {
        project: { id: "project-1", userId: "user-1", name: "雨夜", type: "short_drama", aspectRatio: "16:9", sourceType: "novel", description: "", stylePresetId: "urban-live-action", status: "active", revision: 3, createdAt: "", updatedAt: "" },
        units: [{ id: "chapter-1", projectId: "project-1", kind: "chapter", title: "雨夜来信", sourceText: "正文", wordCount: 2, position: 0, status: "ready", createdAt: "", updatedAt: "" }],
        canvases: [], canvasUnitLinks: [], assetFolders: [], workflows: [], shotArtifacts: [], shotReferences: [], assetCandidates: [],
        assets: [{ id: "asset-1", title: "林默", mediaType: "image", category: "character", status: "ready", primaryVersionId: "asset-version-1", versionCount: 1, usages: [], position: 0, updatedAt: "" }],
        shots: [{ id: "shot-1", projectId: "project-1", unitId: "chapter-1", currentRevisionId: "revision-1", title: "镜头01", description: "旧分镜", position: 0, durationMs: 3000, status: "draft", createdAt: "", updatedAt: "" }],
        shotRevisions: [{ id: "revision-1", shotId: "shot-1", version: 1, plotDescription: "旧分镜", action: "", dialogue: "", shotSize: "", cameraAngle: "", cameraMovement: "", durationMs: 3000, imagePrompt: "", videoPrompt: "", negativePrompt: "", continuityNotes: "", actionBeatsJson: "[]", createdAt: "" }],
    };
}
