import { parseBackendGenerationResult } from "@/services/api/generation-task";
import { registerCanvasProductionTask, type CanvasProductionContext } from "@/services/api/projects";
import type { GenerationTask } from "@/services/api/task-center";

export type CanvasProductionOutput = { resourceId: string; mediaType: "image" | "video"; outputIndex: number; width?: number; height?: number };

export function canvasProductionOutputs(task: GenerationTask, canvasId: string): CanvasProductionOutput[] {
    if (task.projectId !== canvasId) throw new Error("只能回传当前画布的生成任务");
    if (task.status !== "succeeded") return [];
    const result = parseBackendGenerationResult(task);
    const seen = new Set<string>();
    return (task.outputs || []).flatMap(output => {
        if (!output.resourceId || output.materializationErrorCode || (output.mediaType !== "image" && output.mediaType !== "video") || seen.has(output.resourceId)) return [];
        seen.add(output.resourceId);
        const media = output.mediaType === "image" ? result.images?.[output.outputIndex] : result.video;
        return [{ resourceId: output.resourceId, mediaType: output.mediaType, outputIndex: output.outputIndex, width: media?.width, height: media?.height }];
    });
}

export function createCanvasProductionReturn(context: CanvasProductionContext, task: GenerationTask, resourceId: string) {
    const output = canvasProductionOutputs(task, context.canvasId).find(item => item.resourceId === resourceId);
    if (!context.linked || !context.projectId || !context.unitId || !context.shotId || !context.shotRevisionId) throw new Error("请先在项目画布中明确关联本集，再回传生成产物");
    if (!output) throw new Error("所选产物尚无可用的原任务资源，请同步原任务结果后重试");
    if ((output.mediaType === "image" && context.stepKey !== "storyboard") || (output.mediaType === "video" && context.stepKey !== "video")) throw new Error("产物类型与所选制作阶段不一致");
    // 明确确认只使用本次核对的镜头修订；原任务及资源保持不变。
    const snapshot = Object.freeze({ projectId: context.projectId, canvasId: context.canvasId, unitId: context.unitId, shotId: context.shotId, shotRevisionId: context.shotRevisionId, stepKey: context.stepKey, taskId: task.id, resourceId });
    let pending = false;
    let completed = false;
    return {
        snapshot,
        async confirm() {
            if (pending || completed) return null;
            pending = true;
            try {
                const { projectId, canvasId, ...input } = snapshot;
                const result = await registerCanvasProductionTask(projectId, canvasId, input);
                completed = true;
                return result;
            } finally { pending = false; }
        },
    };
}
