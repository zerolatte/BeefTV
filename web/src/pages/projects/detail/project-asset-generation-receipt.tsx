import { Button } from "antd";
import { normalizeTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import type { AssetGenerationBatch, AssetGenerationItem } from "@/services/api/project-asset-generation";
import { categoryLabel, formatTime } from "./shared";

const itemStates: Record<AssetGenerationItem["state"], string> = {
    pending: "待确认生成", admitting: "正在受理", admitted: "已受理", skipped: "已跳过", failed: "未受理", cancelled: "已取消",
};
const batchStates: Record<AssetGenerationBatch["state"], string> = {
    awaiting_confirmation: "等待确认", running: "后台执行中", paused: "等待处理", completed: "批次已处理", cancelled: "剩余项已取消",
};

export function assetBatchLabel(batch: AssetGenerationBatch) {
    return batchStates[batch.state];
}

export function assetBatchHasActiveTasks(batch: AssetGenerationBatch) {
    return batch.state === "running" || batch.items.some((item) => {
        const phase = normalizeTaskOutcome(item.task?.outcome)?.phase;
        return item.state === "admitting" || (Boolean(item.taskId) && (!phase || phase === "running" || phase === "fetching"));
    });
}

export function ProjectAssetGenerationReceipt({ batch, recoveringTaskId, onRecover, onOpenAsset }: {
    batch: AssetGenerationBatch;
    recoveringTaskId?: string;
    onRecover: (taskId: string) => void;
    onOpenAsset: (assetId: string) => void;
}) {
    return <div className="project-asset-generation-receipt">
        <p className="project-asset-muted">{assetBatchLabel(batch)} · {formatTime(batch.createdAt)} · {batch.items.length} 项</p>
        {batch.message ? <p role="status" className="project-asset-error">{batch.message}</p> : null}
        <ul className="project-asset-generation-items">
            {batch.items.map((item) => {
                const outcome = normalizeTaskOutcome(item.task?.outcome);
                const copy = outcome ? taskOutcomeCopy(outcome) : undefined;
                return <li key={item.id}>
                    <div className="project-asset-receipt-heading"><strong>{item.assetTitle}</strong><span>{outcome?.phase === "ready" && item.delivery && !item.delivery.adopted ? "新版本待采用" : copy?.badge || itemStates[item.state]}</span></div>
                    {outcome?.phase === "ready" && item.delivery && !item.delivery.adopted ? <p className="project-asset-muted">生成期间资产已更新，本次图片保存在历史版本中，可查看后采用。</p> : null}
                    <p className="project-asset-muted">{categoryLabel(item.category)} · {item.assetOperation === "character_turnaround" ? "角色三视图" : "设定图"}{item.quote ? ` · ${item.quote.totalCredits} 积分` : ""}</p>
                    {item.message || item.task?.error || (copy && outcome?.phase !== "ready") ? <p className="project-asset-receipt-message">{item.message || item.task?.error || copy?.message}</p> : null}
                    <div className="project-asset-receipt-actions">
                        {outcome?.phase === "retrievable" && item.taskId ? <Button size="small" loading={recoveringTaskId === item.taskId} disabled={Boolean(recoveringTaskId) && recoveringTaskId !== item.taskId} onClick={() => onRecover(item.taskId!)}>继续取回原任务</Button> : null}
                        {outcome?.phase === "ready" ? <Button size="small" onClick={() => onOpenAsset(item.assetId)}>查看资产版本</Button> : null}
                        {item.taskId ? <details><summary>任务标识</summary><code>{item.taskId}</code></details> : null}
                    </div>
                </li>;
            })}
        </ul>
    </div>;
}
