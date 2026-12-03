import type { CanvasStylePreset } from "@/lib/canvas/canvas-style-catalog";
import { createClientId } from "@/lib/client-id";
import { parseGeneratedStory, PromptTemplateOperation, promptTemplateTaskPlaceholder, shortDramaOutlineVariables } from "@/lib/prompts";
import { canRegenerateTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import { parseBackendGenerationResult, runBackendGenerationTask } from "@/services/api/generation-task";
import { GenerationSubmissionUnknownError, submissionAcceptanceUnknown } from "@/services/api/generation-submission";
import { importProjectUnits } from "@/services/api/projects";
import { findGenerationTaskByOperation, queryGenerationTask, recoverTask, waitForGenerationTask, type GenerationTask } from "@/services/api/task-center";
import type { AiConfig } from "@/stores/use-config-store";
import { createUniqueProjectName } from "./project-story-generation";

export type ProjectStoryInput = Parameters<typeof shortDramaOutlineVariables>[0] & { style: CanvasStylePreset | null; config: AiConfig };
export type ProjectStoryAction = "submit" | "query" | "regenerate";
export type ProjectStoryState = {
    input: ProjectStoryInput;
    projectId: string;
    operationId: string;
    task?: GenerationTask;
    retryOf?: string;
    attemptGroupId?: string;
    preview: string;
    status: string;
    error: string;
    busy: boolean;
    createUncertain: boolean;
    submissionUncertain: boolean;
    importStarted: boolean;
    resultInvalid: boolean;
    completed: boolean;
};

const dependencies = {
    createProject: createUniqueProjectName,
    generate: runBackendGenerationTask,
    findTask: findGenerationTaskByOperation,
    queryTask: queryGenerationTask,
    recoverTask,
    waitTask: waitForGenerationTask,
    importUnits: importProjectUnits,
    createId: createClientId,
};

export function projectStoryAction(state: ProjectStoryState): { kind: ProjectStoryAction; label: string } | undefined {
    if (state.busy || state.completed || state.createUncertain || state.importStarted) return undefined;
    if (!state.projectId) return { kind: "submit", label: "重新创建项目" };
    if (!state.task) return state.submissionUncertain ? { kind: "query", label: "查询原任务回执" } : { kind: "submit", label: "继续提交生成" };
    const outcome = state.task.outcome;
    if ((outcome?.phase === "failed" || state.resultInvalid) && canRegenerateTaskOutcome(outcome)) return { kind: "regenerate", label: "重新生成章节" };
    if (outcome?.phase === "retrievable") return { kind: "query", label: "继续取回原结果" };
    return { kind: "query", label: outcome?.phase === "ready" ? "读取原任务结果" : "刷新原任务状态" };
}

// 仅编排当前项目入口；生成和恢复始终复用平台任务，不创建另一套任务状态机。
export function createProjectStorySession(input: ProjectStoryInput, onChange: (state: ProjectStoryState) => void, ports = dependencies) {
    let state: ProjectStoryState = {
        input: structuredClone(input), projectId: "", operationId: ports.createId(), preview: "", status: "", error: "", busy: false,
        createUncertain: false, submissionUncertain: false, importStarted: false, resultInvalid: false, completed: false,
    };
    let pending: Promise<string | undefined> | undefined;
    let observer: AbortController | undefined;
    const update = (value: Partial<ProjectStoryState>) => { state = { ...state, ...value }; onChange(state); };
    const onTaskUpdate = (task: GenerationTask) => {
        if (task.projectId !== state.projectId) throw new Error("任务与当前项目不匹配，请打开项目核对");
        update({ task, submissionUncertain: false });
    };
    const generate = async () => {
        update({ status: "AI 正在生成故事大纲与章节…", resultInvalid: false });
        try {
            return await ports.generate({
                projectId: state.projectId, mode: "text", prompt: promptTemplateTaskPlaceholder("短剧大纲"), config: state.input.config,
                clientOperationId: state.operationId, retryOf: state.retryOf, attemptGroupId: state.attemptGroupId, signal: observer?.signal,
                metadata: { source: "project-story-generator", projectId: state.projectId, promptTemplateOperation: PromptTemplateOperation.ShortDramaOutline, promptTemplateVariables: shortDramaOutlineVariables(state.input) },
                onTaskUpdate, onTextDelta: (preview) => update({ preview }),
            });
        } catch (error) {
            if (!state.task) update({ submissionUncertain: error instanceof GenerationSubmissionUnknownError || submissionAcceptanceUnknown(error) });
            throw error;
        }
    };
    const run = (action: ProjectStoryAction = "submit"): Promise<string | undefined> => {
        if (pending) return pending;
        if (state.completed) return Promise.resolve(state.projectId);
        const available = projectStoryAction(state);
        if (!available || available.kind !== action) return Promise.resolve(undefined);
        observer = new AbortController();
        update({ busy: true, error: "" });
        pending = (async () => {
            try {
                if (!state.projectId) {
                    update({ status: "正在创建项目…" });
                    try {
                        const result = await ports.createProject(state.input.story, state.input.style);
                        update({ projectId: result.project.id });
                    } catch (error) {
                        update({ createUncertain: submissionAcceptanceUnknown(error) });
                        throw error;
                    }
                }
                observer?.signal.throwIfAborted();
                let result;
                if (action === "submit") {
                    result = await generate();
                } else {
                    update({ status: "正在核对原任务…" });
                    let task = state.task ? await ports.queryTask(state.task.id, { signal: observer?.signal }) : await ports.findTask(state.operationId, state.projectId, observer?.signal);
                    if (!task) throw new Error("尚未查到原任务回执，请稍后继续查询；不会重复提交生成。");
                    onTaskUpdate(task);
                    if (action === "regenerate") {
                        if (!canRegenerateTaskOutcome(task.outcome) || (task.outcome?.phase !== "failed" && !state.resultInvalid)) throw new Error("原任务状态已变化，暂不能重新生成，请刷新原任务状态。");
                        update({ operationId: ports.createId(), task: undefined, retryOf: task.id, attemptGroupId: task.attemptGroupId || task.id, submissionUncertain: false });
                        result = await generate();
                    } else {
                        if (task.outcome?.phase === "retrievable") {
                            task = await ports.recoverTask(task.id, { signal: observer?.signal });
                            onTaskUpdate(task);
                        }
                        if (task.outcome?.phase === "running" || task.outcome?.phase === "fetching") {
                            update({ status: "AI 正在生成故事大纲与章节…" });
                            task = await ports.waitTask(task.id, { initialTask: task, signal: observer?.signal, onTaskUpdate, onTextDelta: (preview) => update({ preview }) });
                            onTaskUpdate(task);
                        }
                        if (task.outcome?.phase !== "ready") throw new Error(task.error || (task.outcome ? taskOutcomeCopy(task.outcome).message : "尚未取得原任务状态，请继续查询。"));
                        result = parseBackendGenerationResult(task);
                    }
                }
                observer?.signal.throwIfAborted();
                update({ preview: result.text || state.preview });
                let parsed;
                try {
                    parsed = parseGeneratedStory(result.text || "");
                    if (parsed.chapters.length !== Number(state.input.chapterCount)) throw new Error(`AI 返回 ${parsed.chapters.length} 章，与选择的 ${state.input.chapterCount} 章不一致。原结果已保留，请核对后处理。`);
                } catch (error) {
                    update({ resultInvalid: true });
                    throw error instanceof SyntaxError ? new Error("AI 返回的章节格式无效，原草稿已保留，请核对后处理。") : error;
                }
                update({ status: `正在导入 ${parsed.chapters.length} 个章节…`, importStarted: true });
                await ports.importUnits(state.projectId, parsed.chapters.map(chapter => ({ kind: "chapter", title: chapter.title, sourceText: chapter.content })));
                update({ completed: true, status: "章节已保存" });
                return state.projectId;
            } catch (error) {
                const message = error instanceof Error ? error.message : "AI 生成失败，请检查后再继续";
                const hint = state.importStarted ? "章节写入未确认，请打开已创建项目核对；不会重复导入。" : state.createUncertain ? "项目创建结果尚未确认，请先核对项目列表，避免重复创建。" : "";
                update({ error: [message, hint].filter(Boolean).join("\n") });
                return undefined;
            } finally {
                pending = undefined;
                update({ busy: false });
            }
        })();
        return pending;
    };
    return { snapshot: () => state, run, stopObserving: () => observer?.abort() };
}
