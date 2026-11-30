import { expect, test } from "bun:test";
import { rebaseCanvasDocumentThreeWay, settleInFlightGenerationOverlay } from "../src/lib/canvas/canvas-document-rebase";
import { readyTaskOutcome, runningTaskOutcome } from "../src/lib/task-outcome";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import type { CanvasNodeData } from "../src/types/canvas";

const project = (metadata: CanvasNodeData["metadata"], revision: number): CanvasProject => ({
    id: "canvas-test", title: "测试画布", revision, createdAt: "2026-01-01", updatedAt: "2026-01-01",
    nodes: [{ id: "image-test", type: "image", title: "测试图片", position: { x: 0, y: 0 }, width: 320, height: 240, metadata }],
    connections: [], chatSessions: [], activeChatId: null, viewport: { x: 0, y: 0, k: 1 },
});

test("同任务成功结果已显示时，终态轮询与绑定回执的阶段差异不产生冲突", () => {
    const base = project({ taskId: "task-test", status: "loading", taskStatus: "running", taskOutcome: runningTaskOutcome(), taskStage: "正在取回结果", prompt: "原提示" }, 1);
    const media = { content: "/api/resources/result/file", storageKey: "resource:result", assetId: "asset-result" };
    const local = project({ ...base.nodes[0].metadata, ...media, status: "success", taskStatus: "succeeded", taskOutcome: readyTaskOutcome(), taskStage: "completed", prompt: "用户新提示", generationEffectKeys: ["attach-node:task-test:image-test:0"] }, 1);
    const remote = project({ taskId: "task-test", ...media, status: "success", taskStatus: "succeeded", taskOutcome: readyTaskOutcome(), prompt: "原提示", generationEffectKeys: ["attach-node:task-test:image-test:0"] }, 2);
    const settled = settleInFlightGenerationOverlay({ base, local, remote });
    const result = rebaseCanvasDocumentThreeWay({ base, local: settled, remote });
    expect(result.conflict).toBe(false);
    expect(result.project.nodes[0].metadata).toMatchObject({ ...media, status: "success", prompt: "用户新提示" });
    expect(result.project.nodes[0].metadata?.taskStage).toBeUndefined();
    expect(settleInFlightGenerationOverlay({ base, local: settled, remote })).toBe(settled);
});

test.each(["content", "storageKey", "assetId", "taskId"] as const)("%s 已被用户或新任务替换时不按同一结果消解冲突", key => {
    const base = project({ taskId: "task-test", status: "loading", taskStatus: "running", taskStage: "正在取回结果" }, 1);
    const media = { content: "/api/resources/result/file", storageKey: "resource:result", assetId: "asset-result" };
    const remote = project({ taskId: "task-test", ...media, status: "success", taskStatus: "succeeded", taskOutcome: readyTaskOutcome() }, 2);
    const local = project({ ...remote.nodes[0].metadata, [key]: "用户替换值", taskStage: "completed" }, 1);
    const settled = settleInFlightGenerationOverlay({ base, local, remote });
    expect(settled).toBe(local);
    const result = rebaseCanvasDocumentThreeWay({ base, local: settled, remote });
    expect(result.conflict).toBe(true);
    expect(result.project.nodes[0].metadata?.[key]).toBe("用户替换值");
});

test("同任务终态对齐不会覆盖手工位置、提示词或删改后的图片历史", () => {
    const base = project({ taskId: "task-test", status: "loading", taskStatus: "running", taskStage: "正在取回结果", prompt: "原提示" }, 1);
    const metadata = { taskId: "task-test", status: "success" as const, content: "/api/resources/result/file", storageKey: "resource:result", taskOutcome: readyTaskOutcome() };
    const local = project({ ...metadata, prompt: "用户新提示", imageHistory: [], taskClientOperationId: "本地操作", generationEffectKeys: ["已确认的后续操作"] }, 1);
    local.nodes[0].position = { x: 120, y: 240 };
    const remote = project({ ...metadata, prompt: "原提示" }, 2);
    const settled = settleInFlightGenerationOverlay({ base, local, remote });
    expect(settled.nodes[0].metadata?.imageHistory).toEqual([]);
    expect(settled.nodes[0].metadata?.taskClientOperationId).toBe("本地操作");
    expect(settled.nodes[0].metadata?.generationEffectKeys).toEqual(["已确认的后续操作"]);
    const result = rebaseCanvasDocumentThreeWay({ base, local: settled, remote });
    expect(result.conflict).toBe(false);
    expect(result.project.nodes[0].position).toEqual({ x: 120, y: 240 });
    expect(result.project.nodes[0].metadata?.prompt).toBe("用户新提示");
});

test("终态轮询先把上一版媒体标为成功时，仍采纳当前任务的正式绑定结果", () => {
    const oldMedia = { content: "/api/resources/previous/file", storageKey: "resource:previous", assetId: "asset-previous" };
    const base = project({ ...oldMedia, taskId: "task-new", status: "loading", taskStatus: "running", taskOutcome: runningTaskOutcome() }, 1);
    const local = project({ ...base.nodes[0].metadata, status: "success", taskStatus: "succeeded", taskOutcome: readyTaskOutcome(), taskStage: "completed", prompt: "用户新提示" }, 1);
    const media = { content: "/api/resources/current/file", storageKey: "resource:current", assetId: "asset-current" };
    const remote = project({ ...base.nodes[0].metadata, ...media, status: "success", taskStatus: "succeeded", taskOutcome: readyTaskOutcome() }, 2);
    const settled = settleInFlightGenerationOverlay({ base, local, remote });
    const result = rebaseCanvasDocumentThreeWay({ base, local: settled, remote });
    expect(result.conflict).toBe(false);
    expect(result.project.nodes[0].metadata).toMatchObject({ ...media, prompt: "用户新提示", status: "success" });
    expect(result.project.nodes[0].metadata?.taskStage).toBeUndefined();
});

test("后端重排诊断对象键后，生成成功清理旧诊断不会误判为远端修改", () => {
    const base = project({ taskId: "task-test", status: "loading", taskStatus: "succeeded", taskFailureDiagnostics: { source: "local_result", stage: "fetching" } }, 145);
    const local = structuredClone(base);
    const remote = project({
        ...base.nodes[0].metadata, status: "success", taskOutcome: readyTaskOutcome(), content: "/api/resources/result/file",
        taskFailureDiagnostics: { stage: "fetching", source: "local_result" },
    }, 146);
    const settled = settleInFlightGenerationOverlay({ base, local, remote });
    expect(settled.nodes[0].metadata?.taskFailureDiagnostics).toBeUndefined();
    const result = rebaseCanvasDocumentThreeWay({ base, local: settled, remote });
    expect(result.conflict).toBe(false);
    expect(result.project.nodes[0].metadata?.content).toBe("/api/resources/result/file");
    expect(result.project.nodes[0].metadata?.taskFailureDiagnostics).toBeUndefined();
});

test("后端只重排图片历史对象键时，保留用户本地删除历史的操作", () => {
    const history = [{ id: "history-old", content: "/api/resources/old/file", createdAt: "2026-01-01" }];
    const base = project({ status: "success", imageHistory: history }, 1);
    const local = project({ status: "success", imageHistory: [] }, 1);
    const remote = project({ status: "success", imageHistory: [{ createdAt: "2026-01-01", content: "/api/resources/old/file", id: "history-old" }] }, 2);
    const result = rebaseCanvasDocumentThreeWay({ base, local, remote });
    expect(result.conflict).toBe(false);
    expect(result.project.nodes[0].metadata?.imageHistory).toEqual([]);
    remote.nodes[0].metadata!.imageHistory![0].content = "/api/resources/changed/file";
    expect(rebaseCanvasDocumentThreeWay({ base, local, remote }).conflict).toBe(true);
});
