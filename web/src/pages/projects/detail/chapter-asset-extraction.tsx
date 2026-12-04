import { Button } from "antd";
import { ModelPicker } from "@/components/model-picker";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { canRegenerateTaskOutcome, readTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import type { GenerationTask } from "@/services/api/task-center";
import type { AiConfig } from "@/stores/use-config-store";
import { chapterTaskIdentity } from "./project-chapter-ai";

export function latestChapterAssetTask(tasks: GenerationTask[], chapterId: string) {
    return tasks.filter(task => {
        const identity = chapterTaskIdentity(task);
        return identity?.chapterId === chapterId && identity.kind === "characters";
    }).sort((left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt))[0];
}

export function updateChapterTaskSnapshot(tasks: GenerationTask[], task: GenerationTask) {
    const previous = tasks.find(item => item.id === task.id);
    return [{ ...previous, ...task }, ...tasks.filter(item => item.id !== task.id)]
        .sort((left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt));
}

type StatusProps = {
    task?: GenerationTask;
    busy: boolean;
    applied: boolean;
    disabled?: boolean;
    onRetry: () => void;
    onRefresh: () => void;
    onViewAssets: () => void;
};

export function ChapterAssetExtractionStatus({ task, busy, applied, disabled, onRetry, onRefresh, onViewAssets }: StatusProps) {
    const outcome = readTaskOutcome(task);
    if (!task && !busy) return null;
    let title = "正在处理本次资产提取";
    let description = "任务受理后会在后台继续执行，结果将写入角色与资产的待确认列表。";
    let tone: "info" | "success" | "warning" | "error" = "info";
    let action;
    if (!busy && outcome?.phase === "failed") {
        title = "本章资产提取失败";
        description = task?.error || taskOutcomeCopy(outcome).message;
        tone = "error";
        action = canRegenerateTaskOutcome(outcome)
            ? <Button size="small" disabled={disabled} onClick={onRetry}>重新提取</Button>
            : <Button size="small" onClick={onRefresh}>刷新任务状态</Button>;
    } else if (!busy && outcome?.phase === "ready") {
        title = applied ? "本章资产提取已完成" : "提取结果尚未写入资产";
        description = applied ? "结果已写入项目资产，可查看提取内容并确认需要采用的资产。" : "生成结果仍保留，可重新读取原结果继续写入，无需再次提取。";
        tone = applied ? "success" : "warning";
        action = applied
            ? <Button size="small" onClick={onViewAssets}>查看提取结果</Button>
            : <Button size="small" onClick={onRefresh}>重新读取结果</Button>;
    } else if (!busy && outcome?.phase === "retrievable") {
        title = "资产提取结果待取回";
        description = task?.error || taskOutcomeCopy(outcome).message;
        tone = "warning";
        action = <Button size="small" onClick={onRefresh}>刷新原任务状态</Button>;
    }
    return <div className="shrink-0 border-b border-border px-4 py-3">
        <Callout tone={tone} title={title} role={tone === "error" ? "alert" : "status"} className="[overflow-wrap:anywhere]">
            <p className="whitespace-pre-wrap">{description}</p>
            {action ? <div className="mt-2 flex flex-wrap gap-2">{action}</div> : null}
        </Callout>
    </div>;
}

export function ChapterAssetExtractionModal({ open, busy, chapterTitle, config, model, onModelChange, onMissingConfig, onCancel, onSubmit }: {
    open: boolean;
    busy: boolean;
    chapterTitle?: string;
    config: AiConfig;
    model: string;
    onModelChange: (model: string) => void;
    onMissingConfig: () => void;
    onCancel: () => void;
    onSubmit: () => void;
}) {
    return <AppModal flush title="提取章节角色、场景与道具" classNames={{ header: "sr-only" }} open={open} footer={null} width={500} onCancel={onCancel}>
        <div className="flex max-h-[85dvh] min-h-0 flex-col text-[var(--user-ink)]">
            <header className="shrink-0 border-b border-border px-5 py-4 pr-12"><h2 className="text-base font-medium leading-[22px]">提取章节角色、场景与道具</h2></header>
            <div className="grid min-h-0 gap-4 overflow-y-auto px-5 py-4">
                <div>
                    <p className="text-xs leading-[18px] text-[var(--user-ink-muted)]">当前章节</p>
                    <p className="mt-1 text-sm font-medium leading-[22px] [overflow-wrap:anywhere]">{chapterTitle}</p>
                    <p className="mt-2 text-sm leading-[22px] text-[var(--user-ink-muted)]">正文会交给本次选择的文本模型分析，提取结果进入“角色与资产”待确认列表。</p>
                </div>
                <label className="block">
                    <span className="mb-1.5 block text-xs font-medium text-[var(--user-ink-muted)]">文本模型</span>
                    <ModelPicker config={config} capability="text" value={model} onChange={onModelChange} variant="creation" fullWidth placeholder="选择用于提取角色、场景与道具的文本模型" onMissingConfig={onMissingConfig} />
                </label>
            </div>
            <footer className="flex shrink-0 flex-wrap justify-end gap-2 border-t border-border px-5 py-3">
                <Button onClick={onCancel}>取消</Button>
                <Button type="primary" disabled={!model || busy} loading={busy} onClick={onSubmit}>开始提取</Button>
            </footer>
        </div>
    </AppModal>;
}
