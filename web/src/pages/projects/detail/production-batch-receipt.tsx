import { Button } from "antd";
import { Callout } from "@/components/ui/product/callout";
import { normalizeTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import type { ProductionBatch } from "@/services/api/project-production";
import type { ProjectDetail } from "@/services/api/projects";
import { workflowTaskAction } from "./workflow-task-actions";

export function ProductionBatchReceipt({ item, kind, detail, onOpenShot }: {
    item: ProductionBatch["items"][number];
    kind: ProductionBatch["kind"];
    detail: ProjectDetail;
    onOpenShot: (shotId: string, stage: "storyboard" | "previz" | "video") => void;
}) {
    const shot = detail.shots.find(value => value.id === item.shotId);
    const task = item.taskId ? detail.tasks.find(value => value.id === item.taskId) : undefined;
    const outcome = normalizeTaskOutcome(task?.outcome);
    const action = workflowTaskAction(task);
    const badge = !item.taskId ? "未受理" : outcome ? taskOutcomeCopy(outcome).badge : "等待任务状态";
    const stage = task?.clientContext?.artifactType === "action_board" ? "previz" : kind === "video" ? "video" : "storyboard";
    const openLabel = outcome?.phase === "ready" ? "查看产物" : task && action.kind === "recover" ? "打开镜头继续取回" : task && action.kind === "generate" ? "打开镜头重新生成" : "查看镜头";
    return <li className="space-y-2 border-t border-border pt-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
            <strong className="text-sm font-medium leading-[22px] [overflow-wrap:anywhere]">{shot?.title || "原镜头已移除"}</strong>
            <span className="text-xs leading-[18px] text-[var(--user-ink-muted)]">{badge}</span>
        </div>
        {item.taskId ? <details className="text-xs leading-[18px] text-[var(--user-ink-muted)]"><summary className="cursor-pointer">任务标识</summary><code className="mt-1 block select-text [overflow-wrap:anywhere]">{item.taskId}</code></details> : null}
        {!item.taskId && item.error ? <Callout tone="error" role="alert" className="[overflow-wrap:anywhere]">{item.error}</Callout> : null}
        {task && (task.error || action.message) ? <p className="text-sm leading-[22px] text-[var(--user-ink-muted)] [overflow-wrap:anywhere]">{task.error || action.message}</p> : null}
        {shot ? <Button size="small" onClick={() => onOpenShot(shot.id, stage)}>{openLabel}</Button> : null}
    </li>;
}
