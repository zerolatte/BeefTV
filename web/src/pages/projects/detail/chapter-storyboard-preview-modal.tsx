import { Button } from "antd";
import { useEffect, useRef, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { ApiError } from "@/services/api/request";
import type { ChapterStoryboardPreview } from "./chapter-storyboard-preview";

type Props = {
    preview: ChapterStoryboardPreview | null;
    onClose: () => void;
    onApplied: (preview: ChapterStoryboardPreview) => void;
    onFailed: () => void;
};

export function ChapterStoryboardPreviewModal({ preview, onClose, onApplied, onFailed }: Props) {
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const activePreviewRef = useRef(preview);
    activePreviewRef.current = preview;
    useEffect(() => {
        activePreviewRef.current = preview;
        setSaving(false);
        setError(null);
        return () => { activePreviewRef.current = null; };
    }, [preview]);
    if (!preview) return null;
    const { snapshot } = preview;
    const requiresReview = isStoryboardPreviewConflict(error);
    const close = () => {
        if (preview.dismiss()) onClose();
    };
    const apply = async () => {
        if (saving || requiresReview) return;
        setSaving(true);
        setError(null);
        try {
            const count = await preview.confirm();
            if (count !== null && activePreviewRef.current === preview) onApplied(preview);
        } catch (failure) {
            if (activePreviewRef.current !== preview) return;
            setError(failure);
            onFailed();
        } finally {
            if (activePreviewRef.current === preview) setSaving(false);
        }
    };
    return <AppModal flush title={null} open footer={null} width={860} onCancel={close} closable={!saving} mask={{ closable: !saving }} keyboard={!saving}>
        <div className="flex max-h-[85dvh] min-h-0 flex-col text-[var(--user-ink)]">
            <header className="shrink-0 border-b border-border px-5 py-4 pr-12">
                <h2 className="text-base font-medium leading-[22px]">预览章节分镜</h2>
                <p className="mt-1 break-words text-sm leading-[22px] text-[var(--user-ink-muted)]">{snapshot.chapterTitle} · {snapshot.shots.length} 个镜头 · 约 {snapshot.shots.reduce((sum, shot) => sum + shot.durationMs, 0) / 1000} 秒</p>
            </header>
            <div className="thin-scrollbar min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain px-5 py-4">
                <ChapterStoryboardPreviewContent preview={preview} error={error} />
            </div>
            <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-border px-5 py-3">
                <Button disabled={saving} onClick={close}>{requiresReview ? "关闭并重新核对" : "先不写入"}</Button>
                <Button type="primary" danger={Boolean(snapshot.impact.shotCount)} disabled={requiresReview} loading={saving} onClick={() => void apply()}>确认写入分镜</Button>
            </footer>
        </div>
    </AppModal>;
}

export function ChapterStoryboardPreviewContent({ preview, error }: { preview: ChapterStoryboardPreview; error?: unknown }) {
    const { snapshot } = preview;
    const impact = snapshot.impact;
    return <>
        <p className="text-sm leading-6 text-[var(--user-ink-muted)]">请逐镜核对。确认后才会写入本章；先不写入时，生成结果仍保留。此操作不会重新生成或再次扣费。</p>
        {impact.shotCount ? <Callout tone="warning" title={`确认后替换当前 ${impact.shotCount} 个镜头`}>
            <p>替换将移除 {impact.shotCount} 个镜头、{impact.revisionCount} 个脚本版本、{impact.referenceCount} 个资产引用{impact.candidateCount ? `及 ${impact.candidateCount} 个相关候选资产` : ""}，此操作无法撤销。</p>
            <p className="mt-1">已有生成产物、定稿、剪辑或交付引用，或者生成任务仍在运行、可继续取回结果时，不能覆盖，请复制为新集处理。已明确失败且无结果的任务不阻止替换。</p>
        </Callout> : null}
        {error ? <Callout tone="error" title="分镜写入未完成" role="alert" className="whitespace-pre-wrap [overflow-wrap:anywhere]">
            <p>{error instanceof Error ? error.message : "分镜写入失败，请重试"}</p>
            {isStoryboardPreviewConflict(error) ? <p className="mt-1">项目已刷新。请关闭预览，重新核对当前分镜后再确认写入；本次生成结果仍保留。</p> : null}
        </Callout> : null}
        <ol className="space-y-3">
            {snapshot.shots.map((shot, index) => <li key={index} className="rounded-lg border border-border p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h3 className="text-sm font-medium leading-[22px]">{shot.title}</h3>
                    <span className="text-xs leading-[18px] tabular-nums text-[var(--user-ink-muted)]">{shot.durationMs / 1000} 秒</span>
                </div>
                <dl className="mt-3 grid gap-3 text-sm leading-[22px]">
                    <PreviewField label="画面" value={shot.revision.plotDescription} />
                    <PreviewField label="对白" value={shot.revision.dialogue || "无对白"} />
                    <PreviewField label="镜头" value={[shot.revision.shotSize, shot.revision.cameraAngle, shot.revision.cameraMovement].filter(Boolean).join(" · ")} />
                    <PreviewField label="动作与声音" value={shot.revision.action} />
                    <PreviewField label="连续性" value={shot.revision.continuityNotes} />
                    <PreviewField label="固定资产" value={shot.assetVersionIds.map((id) => snapshot.assetLabels[id]).filter(Boolean).join("、")} />
                </dl>
                <details className="mt-3 text-sm leading-[22px]">
                    <summary className="cursor-pointer text-[var(--user-ink-muted)]">图片与视频提示词</summary>
                    <dl className="mt-3 grid gap-3">
                        <PreviewField label="图片提示词" value={shot.revision.imagePrompt} />
                        <PreviewField label="视频提示词" value={shot.revision.videoPrompt} />
                        <PreviewField label="负向提示词" value={shot.revision.negativePrompt} />
                    </dl>
                </details>
            </li>)}
        </ol>
    </>;
}

function PreviewField({ label, value }: { label: string; value?: string }) {
    if (!value) return null;
    return <div><dt className="mb-1 text-xs font-medium leading-[18px] text-[var(--user-ink-muted)]">{label}</dt><dd className="whitespace-pre-wrap [overflow-wrap:anywhere]">{value}</dd></div>;
}

export function isStoryboardPreviewConflict(error: unknown) {
    return error instanceof ApiError && error.status === 409 && (error.reason === "project_unit_shots_changed" || error.reason === "project_revision_conflict");
}
