import { expect, test } from "bun:test";
import { deliveryPendingTaskOutcome, fetchingTaskOutcome, notChargedTaskOutcome, normalizeTaskOutcome, resultTargetUnavailableTaskOutcome, runningTaskOutcome } from "@/lib/task-outcome";
import { latestWorkflowShotTask, performWorkflowTaskAction, workflowTaskAction } from "@/pages/projects/detail/workflow-task-actions";
import type { GenerationTask } from "@/services/api/task-center";

test("旧任务迟到更新不覆盖当前镜头最新提交的任务动作", () => {
    const context = { shotId: "shot-1", artifactType: "video" };
    const tasks = [
        { id: "old", createdAt: "2026-01-01", updatedAt: "2026-01-03", clientContext: context, outcome: notChargedTaskOutcome() },
        { id: "new", createdAt: "2026-01-02", updatedAt: "2026-01-02", clientContext: context, outcome: deliveryPendingTaskOutcome() },
    ] as GenerationTask[];
    expect(latestWorkflowShotTask(tasks, "shot-1", "video")?.id).toBe("new");
    expect(workflowTaskAction(latestWorkflowShotTask(tasks, "shot-1", "video")).kind).toBe("recover");
    expect(latestWorkflowShotTask(tasks, "shot-2", "video")).toBeUndefined();
});

test("已有旧产物或失败状态不改变outcome的继续取回动作", async () => {
    const calls: string[] = [];
    const task = { id: "original-task", status: "failed", outcome: deliveryPendingTaskOutcome() };
    expect(workflowTaskAction(task).kind).toBe("recover");
    await performWorkflowTaskAction(task, {
        recover: async id => { calls.push(`recover:${id}`); },
        generate: async () => { calls.push("new-task"); },
        confirm: async () => { throw new Error("取回不要求重新生成确认"); },
    });
    expect(calls).toEqual(["recover:original-task"]);
});

test("生成中、落盘中、禁止重生和缺失outcome都不发新任务", async () => {
    let calls = 0;
    for (const outcome of [runningTaskOutcome(), fetchingTaskOutcome(), resultTargetUnavailableTaskOutcome(), undefined]) {
        await performWorkflowTaskAction({ id: "task", outcome }, { generate: async () => { calls++; }, recover: async () => { calls++; }, confirm: async () => true });
    }
    expect(calls).toBe(0);
});

test("重新生成需确认时尊重取消，并保留后端费用说明", async () => {
    let calls = 0;
    const task = { id: "task", outcome: normalizeTaskOutcome({ phase: "failed", regenerate: "confirm", reason: "charged_result_unrecoverable" }) };
    for (const approved of [false, true]) {
        await performWorkflowTaskAction(task, {
            generate: async () => { calls++; }, recover: async () => { throw new Error("不应取回"); },
            confirm: async copy => { expect(copy.content).toContain("再扣一次"); return approved; },
        });
        expect(calls).toBe(approved ? 1 : 0);
    }
});

test("首次生成与后端明确允许的失败重试才创建新任务", async () => {
    let calls = 0;
    for (const task of [undefined, { id: "task", outcome: notChargedTaskOutcome() }]) {
        await performWorkflowTaskAction(task, { generate: async () => { calls++; }, recover: async () => {}, confirm: async () => { throw new Error("无需确认"); } });
    }
    expect(calls).toBe(2);
});
