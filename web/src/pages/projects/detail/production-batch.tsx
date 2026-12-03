import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Select, Space } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { createProductionBatch, listProductionBatches, syncProductionOutputs, type ProductionBatch } from "@/services/api/project-production";
import { createUnitWorkflow, type ProjectDetail } from "@/services/api/projects";
import { findGenerationTaskByOperation } from "@/services/api/task-center";
import { submitBackendGenerationTask } from "@/services/api/generation-task";
import type { AiConfig } from "@/stores/use-config-store";
import { http } from "@/services/api/request";
import { useNavigate } from "react-router";
import { buildShotAssetReferenceContext, resolveShotAssetMentionPrompt } from "./workflow-shot-references";
import { latestWorkflowShotTask, workflowTaskAction } from "./workflow-task-actions";
import { ProductionBatchReceipt } from "./production-batch-receipt";

export function ProductionBatchActions({ detail, unitId, config, mode, stage, onRefresh, onOpenShot }: { detail: ProjectDetail; unitId: string; config: AiConfig; mode: "image" | "video"; stage: string; onRefresh: () => Promise<void>; onOpenShot: (shotId: string, stage: "storyboard" | "previz" | "video") => void }) {
    const projectId = detail.project.id;
    const { message, modal } = App.useApp();
    const navigate = useNavigate();
    const [selected, setSelected] = useState<string[]>([]);
    const [busy, setBusy] = useState(false);
    const [errors, setErrors] = useState<string[]>([]);
    const [receiptsOpen, setReceiptsOpen] = useState(false);
    const pendingBatch = useRef<{ key: string; operationId: string } | null>(null);
    const query = useQuery({ queryKey: ["production-batches", projectId, unitId], queryFn: () => listProductionBatches(projectId, unitId), refetchInterval: 4000 });
    const batches = (query.data?.batches || []).slice(0, 3);
    const pendingCount = batches.reduce((count, batch) => count + batch.items.filter(item => !item.taskId).length, 0);
    const submit = async (existing?: ProductionBatch) => {
        if (busy) return;
        setBusy(true); setErrors([]);
        const failures: string[] = [];
        try {
            const key = JSON.stringify([unitId, mode, selected]);
            if (!pendingBatch.current || pendingBatch.current.key !== key) pendingBatch.current = { key, operationId: crypto.randomUUID() };
            const batch = existing || await createProductionBatch(projectId, unitId, mode, selected, pendingBatch.current.operationId);
            pendingBatch.current = null;
            const workflow = await createUnitWorkflow(projectId, unitId);
            const stepKey = batch.kind === "video" ? "video" : stage === "previz" ? "previz" : "storyboard";
            const step = workflow.workflow.steps.find(item => item.stepKey === stepKey);
            if (!step) throw new Error("制作步骤不可用");
            for (const item of batch.items) {
                try {
                    if (item.taskId || await findGenerationTaskByOperation(item.operationId, projectId)) continue;
                    const shot = detail.shots.find(value => value.id === item.shotId);
                    const revision = detail.shotRevisions.find(value => value.id === item.shotRevisionId);
                    if (!shot || !revision || shot.currentRevisionId !== item.shotRevisionId) throw new Error("镜头已修改，请重新选择生成");
                    const task = latestWorkflowShotTask(detail.tasks || [], shot.id, stepKey === "previz" ? "action_board" : stepKey);
                    const action = workflowTaskAction(task);
                    if (action.kind !== "generate") throw new Error(action.kind === "recover" ? "原任务仍可取回，请先打开该镜头继续取回" : action.message);
                    if (action.confirmation && !await modal.confirm({ ...action.confirmation, title: `${shot.title}：${action.confirmation.title || "确认重新生成？"}`, okText: "确认重新生成", cancelText: "取消" })) throw new Error("已取消重新生成，未创建新任务");
                    const references = buildShotAssetReferenceContext(detail, shot.id);
                    const prompt = resolveShotAssetMentionPrompt(batch.kind === "video" ? revision.videoPrompt || revision.plotDescription : revision.imagePrompt || revision.plotDescription, references, { dialogue: revision.dialogue });
                    await submitBackendGenerationTask({ projectId, mode: batch.kind, config, prompt, clientOperationId: item.operationId, referenceImages: references.referenceImages,
                        metadata: { domainProjectId: projectId, unitId, shotId: shot.id, shotRevisionId: item.shotRevisionId, workflowStepId: step.id, artifactType: stepKey === "previz" ? "action_board" : stepKey, productionBatchId: batch.id, role: "output", source: "short-drama-workflow" },
                    });
                } catch (error) { failures.push(`${detail.shots.find(shot => shot.id === item.shotId)?.title || item.shotId}：${error instanceof Error ? error.message : "提交失败"}`); }
            }
            setErrors(failures);
            if (failures.length) setReceiptsOpen(true);
            await query.refetch(); await onRefresh();
            if (!failures.length) message.success("本批任务已受理，关闭页面后继续生成");
        } catch (error) { message.error(error instanceof Error ? error.message : "批次创建失败"); }
        finally { setBusy(false); }
    };
    return <div className="workflow-production-batch">
        <div className="workflow-batch-toolbar">
            <Select mode="multiple" className="workflow-batch-shot-select" maxTagCount="responsive" aria-label="本集批量镜头" placeholder="选择本集镜头" value={selected} onChange={setSelected} options={detail.shots.filter(shot => shot.unitId === unitId).map(shot => ({ value: shot.id, label: shot.title }))} />
            <Button loading={busy} disabled={!selected.length} onClick={() => void submit()}>批量生成{mode === "video" ? "视频" : "图片"}</Button>
            <Button onClick={() => void syncProductionOutputs(projectId, unitId).then(onRefresh).catch(error => message.error(error.message))}>同步原任务结果</Button>
            <Button onClick={() => setReceiptsOpen(true)}>生成回执{query.isError ? " · 读取失败" : pendingCount ? ` · ${pendingCount} 项待处理` : ""}</Button>
            <Button disabled={busy} onClick={() => {
                setBusy(true);
                void http.post<{ unit: { id: string } }>(`/projects/${encodeURIComponent(projectId)}/units/${encodeURIComponent(unitId)}/duplicate`, {})
                    .then(async result => { await onRefresh(); navigate(`/projects/${projectId}/workflow/${result.unit.id}/storyboard`); })
                    .catch(error => message.error(error.message)).finally(() => setBusy(false));
            }}>复制为新集</Button>
        </div>
        <AppModal flush open={receiptsOpen} title={null} footer={null} width={640} onCancel={() => setReceiptsOpen(false)}>
            <div className="flex max-h-[80dvh] min-h-0 flex-col text-[var(--user-ink)]">
                <header className="shrink-0 border-b border-border px-5 py-4 pr-12"><h2 className="text-base font-medium leading-[22px]">本集生成回执</h2></header>
                <div className="thin-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto overscroll-contain px-5 py-4">
                    {query.isError ? <Callout tone="error" title="回执读取失败" role="alert"><p>{query.error instanceof Error ? query.error.message : "请重试读取本集回执"}</p><Button className="mt-2" loading={query.isFetching} onClick={() => void query.refetch()}>重试读取</Button></Callout> : null}
                    {errors.map((error, index) => <Callout key={index} tone="error" role="alert" className="[overflow-wrap:anywhere]">{error}</Callout>)}
                    {batches.map(batch => <section key={batch.id} className="space-y-2 rounded-lg border border-border p-3">
                        <Space wrap><span className="text-sm leading-[22px]">{batch.kind === "video" ? "视频" : "图片"}批次：{batch.items.filter(item => item.taskId).length}/{batch.items.length} 已受理</span>{batch.items.some(item => !item.taskId) && <Button size="small" disabled={busy || batch.kind !== mode} onClick={() => void submit(batch)}>查询回执并继续未受理项</Button>}</Space>
                        <ul className="space-y-3">{batch.items.map(item => <ProductionBatchReceipt key={item.id} item={item} kind={batch.kind} detail={detail} onOpenShot={(shotId, nextStage) => { setReceiptsOpen(false); onOpenShot(shotId, nextStage); }} />)}</ul>
                    </section>)}
                    {!query.isError && !batches.length && !errors.length ? <p className="text-sm leading-[22px] text-[var(--user-ink-muted)]">{query.isPending ? "正在读取生成回执…" : "本集还没有批量生成记录"}</p> : null}
                </div>
                <footer className="flex shrink-0 justify-end border-t border-border px-5 py-3"><Button onClick={() => setReceiptsOpen(false)}>关闭</Button></footer>
            </div>
        </AppModal>
    </div>;
}
