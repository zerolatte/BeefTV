import { canRecoverTaskOutcome, canRegenerateTaskOutcome, isRegenerateConfirm, normalizeTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import type { GenerationTask } from "@/services/api/task-center";

type Task = Pick<GenerationTask, "id" | "outcome">;

export function latestWorkflowShotTask(tasks: GenerationTask[], shotId: string, artifactType: string) {
    return tasks.filter(task => task.clientContext?.shotId === shotId && task.clientContext?.artifactType === artifactType)
        .sort((left, right) => right.createdAt.localeCompare(left.createdAt) || right.updatedAt.localeCompare(left.updatedAt))[0];
}

export function workflowTaskAction(task?: Task) {
    if (!task) return { kind: "generate" as const, label: "生成", message: "", confirmation: undefined };
    const outcome = normalizeTaskOutcome(task.outcome);
    if (!outcome) return { kind: "blocked" as const, label: "等待任务状态", message: "任务结果状态尚未返回，请刷新后重试。", confirmation: undefined };
    const copy = taskOutcomeCopy(outcome);
    const confirmation = isRegenerateConfirm(outcome) ? { title: copy.confirmTitle, content: copy.confirmContent } : undefined;
    if (canRecoverTaskOutcome(outcome)) return { kind: "recover" as const, label: "继续取回原任务", message: copy.message, confirmation };
    if (outcome.phase === "running" || outcome.phase === "fetching") return { kind: "wait" as const, label: copy.badge, message: copy.message, confirmation };
    if (canRegenerateTaskOutcome(outcome)) return { kind: "generate" as const, label: "重新生成", message: copy.message, confirmation };
    return { kind: "blocked" as const, label: copy.badge, message: copy.message, confirmation };
}

export async function performWorkflowTaskAction(task: Task | undefined, actions: {
    generate: () => Promise<void>;
    recover: (taskId: string) => Promise<void>;
    confirm: (copy: { title?: string; content?: string }) => Promise<boolean>;
}) {
    const action = workflowTaskAction(task);
    if (action.kind === "recover" && task) {
        await actions.recover(task.id);
    } else if (action.kind === "generate") {
        if (action.confirmation && !await actions.confirm(action.confirmation)) return;
        await actions.generate();
    }
}
