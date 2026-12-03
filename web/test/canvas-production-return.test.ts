import { afterEach, describe, expect, test } from "bun:test";
import { canvasProductionOutputs, createCanvasProductionReturn } from "@/services/canvas-production-return";
import { apiClient, ApiError } from "@/services/api/request";
import type { CanvasProductionContext } from "@/services/api/projects";
import type { GenerationTask } from "@/services/api/task-center";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => { apiClient.defaults.adapter = originalAdapter; });

describe("画布显式回传候选", () => {
    test("统一解析全部权威图片，过滤未保存输出、失败输出和重复资源", () => {
        const generated = task();
        generated.resultJson = JSON.stringify({ images: [{ dataUrl: "", width: 1024, height: 1024 }, { dataUrl: "", width: 1536, height: 1024 }] });
        generated.outputs!.push({ outputIndex: 2, mediaType: "image", resourceId: "res-2" }, { outputIndex: 3, mediaType: "image" }, { outputIndex: 4, mediaType: "image", resourceId: "failed", materializationErrorCode: "save_failed" });
        expect(canvasProductionOutputs(generated, "canvas-1")).toEqual([
            { resourceId: "res-1", mediaType: "image", outputIndex: 0, width: 1024, height: 1024 },
            { resourceId: "res-2", mediaType: "image", outputIndex: 1, width: 1536, height: 1024 },
        ]);
    });

    test("只有权威输出的任务也能回传，其他画布与未完成任务不能提交", () => {
        expect(canvasProductionOutputs(task(), "canvas-1")).toHaveLength(2);
        expect(canvasProductionOutputs({ ...task(), status: "running" }, "canvas-1")).toEqual([]);
        expect(() => canvasProductionOutputs(task(), "other-canvas")).toThrow("当前画布");
        expect(() => createCanvasProductionReturn({ ...context(), linked: false }, task(), "res-1")).toThrow("明确关联");
        expect(() => createCanvasProductionReturn(context(), task(), "not-authoritative")).toThrow("原任务资源");
        expect(() => createCanvasProductionReturn({ ...context(), stepKey: "video" }, task(), "res-1")).toThrow("类型");
    });

    test("打开确认不写入，明确确认固定原任务、资源和镜头修订且不触碰定稿", async () => {
        const writes = captureWrites();
        const selected = context();
        const generated = task();
        const prepared = createCanvasProductionReturn(selected, generated, "res-2");
        selected.shotRevisionId = "later-revision";
        generated.id = "later-task";
        expect(writes).toHaveLength(0);
        expect(await prepared.confirm()).toBeTruthy();
        expect(writes).toEqual([{ method: "post", url: "/projects/project-1/canvases/canvas-1/production-context", body: { unitId: "unit-1", shotId: "shot-1", shotRevisionId: "revision-1", stepKey: "storyboard", taskId: "task-1", resourceId: "res-2" } }]);
        expect(await prepared.confirm()).toBeNull();
        expect(writes).toHaveLength(1);
    });

    test("重复点击只提交一次，失败完整上抛，重试保持冻结请求", async () => {
        let release!: () => void;
        const gate = new Promise<void>(resolve => { release = resolve; });
        let attempts = 0;
        const failure = new ApiError("镜头已变化，请查看当前版本后重新确认关联", { status: 409, reason: "production_revision_conflict" });
        const writes = captureWrites(async () => { await gate; if (++attempts === 1) throw failure; });
        const prepared = createCanvasProductionReturn(context(), task(), "res-1");
        const first = prepared.confirm();
        expect(await prepared.confirm()).toBeNull();
        release();
        await expect(first).rejects.toBe(failure);
        expect(await prepared.confirm()).toBeTruthy();
        expect(writes[0]).toEqual(writes[1]);
    });
});

function captureWrites(before?: () => Promise<void>) {
    const writes: { method?: string; url?: string; body: unknown }[] = [];
    apiClient.defaults.adapter = async config => {
        writes.push({ method: config.method, url: config.url, body: JSON.parse(config.data) });
        await before?.();
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { taskId: "task-1", resourceId: "res-1" }, msg: "ok" } };
    };
    return writes;
}

function context(): CanvasProductionContext {
    return { projectId: "project-1", canvasId: "canvas-1", unitId: "unit-1", shotId: "shot-1", shotRevisionId: "revision-1", stepKey: "storyboard", artifactType: "image", workflowStepId: "step-1", linked: true, workflowAvailable: true };
}

function task(): GenerationTask {
    return { id: "task-1", projectId: "canvas-1", type: "image", status: "succeeded", prompt: "雨夜", attempts: 1, createdAt: "", updatedAt: "", outputs: [{ outputIndex: 0, mediaType: "image", resourceId: "res-1" }, { outputIndex: 1, mediaType: "image", resourceId: "res-2" }] };
}
