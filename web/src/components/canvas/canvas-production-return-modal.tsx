import { useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Select } from "antd";
import { useQuery } from "@tanstack/react-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { getCanvasProductionContext, getProjectUnitWorkspace } from "@/services/api/projects";
import { queryGenerationTask } from "@/services/api/task-center";
import { resourceFileUrl } from "@/services/api/resources";
import { ApiError } from "@/services/api/request";
import { canvasProductionOutputs, createCanvasProductionReturn } from "@/services/canvas-production-return";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

export function CanvasProductionReturnModal({ canvas, unitId, onClose }: { canvas: CanvasProject; unitId: string; onClose: () => void }) {
    const { message } = App.useApp();
    const [source, setSource] = useState<{ nodeId: string; taskId: string }>();
    const [resourceId, setResourceId] = useState<string>();
    const [shotId, setShotId] = useState<string>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();
    const alive = useRef(true);
    const submitting = useRef(false);
    useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
    const nodes = canvas.nodes.filter(node => node.metadata?.taskId && (node.type === "image" || node.type === "video"));
    const workspace = useQuery({ queryKey: ["canvas-return-shots", canvas.projectId, unitId], queryFn: () => getProjectUnitWorkspace(canvas.projectId!, unitId) });
    const outputs = useQuery({ queryKey: ["canvas-return-outputs", canvas.id, source?.taskId], enabled: Boolean(source), queryFn: async ({ signal }) => {
        const task = await queryGenerationTask(source!.taskId, { signal });
        return { task, outputs: canvasProductionOutputs(task, canvas.id) };
    } });
    const output = outputs.data?.outputs.find(item => item.resourceId === resourceId);
    const context = useQuery({ queryKey: ["canvas-return-context", canvas.projectId, canvas.id, unitId, shotId, output?.mediaType], enabled: Boolean(shotId && output), queryFn: () => getCanvasProductionContext(canvas.projectId!, canvas.id, { unitId, shotId: shotId!, stepKey: output!.mediaType === "image" ? "storyboard" : "video" }), staleTime: 0 });
    const prepared = useMemo(() => {
        if (!context.data?.context.linked || !outputs.data || !resourceId) return undefined;
        return createCanvasProductionReturn(context.data.context, outputs.data.task, resourceId);
    }, [context.data, outputs.data, resourceId]);
    const failure = error || workspace.error || outputs.error || context.error;
    const conflict = error instanceof ApiError && error.reason === "production_revision_conflict";
    const confirm = async () => {
        if (!prepared || submitting.current) return;
        submitting.current = true;
        setBusy(true);
        setError(undefined);
        try {
            const result = await prepared.confirm();
            if (!result || !alive.current) return;
            message.success("已回传为候选，请到制片页人工定稿");
            onClose();
        } catch (caught) { if (alive.current) setError(caught); }
        finally { submitting.current = false; if (alive.current) setBusy(false); }
    };
    return <AppModal open flush title={null} footer={null} width={600} onCancel={() => { if (!submitting.current) onClose(); }} closable={!busy} maskClosable={!busy} keyboard={!busy}>
        <div data-canvas-no-zoom className="flex max-h-[85dvh] flex-col">
            <div className="shrink-0 border-b border-border px-6 py-4 text-base font-medium">回传生成产物</div>
            <div className="min-h-0 space-y-4 overflow-y-auto p-6">
                <p className="text-sm text-muted-foreground">回传到{workspace.data?.unit.title || "当前集"}的镜头候选。保留原定稿；回传不会发起生成或再次计费。</p>
                <label className="block space-y-1"><span className="text-xs font-medium">生成节点</span><Select aria-label="选择回传生成节点" className="w-full" disabled={busy} value={source?.nodeId} placeholder="选择本画布的生成节点" options={nodes.map(node => ({ label: node.title || (node.type === "image" ? "图片节点" : "视频节点"), value: node.id }))} onChange={nodeId => { const node = nodes.find(item => item.id === nodeId)!; setSource({ nodeId, taskId: node.metadata!.taskId! }); setResourceId(undefined); setShotId(undefined); setError(undefined); }} /></label>
                {!nodes.length && <p className="text-sm text-muted-foreground">本画布还没有图片或视频生成任务。先完成生成，再回传原任务产物。</p>}
                {source && <label className="block space-y-1"><span className="text-xs font-medium">原任务产物</span><Select aria-label="选择回传产物" className="w-full" disabled={busy || outputs.isPending} loading={outputs.isFetching} value={resourceId} placeholder="明确选择要回传的产物" options={(outputs.data?.outputs || []).map(item => ({ value: item.resourceId, label: `${item.mediaType === "image" ? "图片" : "视频"} ${item.outputIndex + 1}${item.width && item.height ? ` · ${item.width}×${item.height}` : ""}` }))} onChange={value => { setResourceId(value); setError(undefined); }} /></label>}
                {source && outputs.isSuccess && !outputs.data.outputs.length && <p role="status" className="text-sm text-muted-foreground">原任务尚无可回传的本地图片或视频产物。</p>}
                {output && <div className="overflow-hidden rounded border border-border">{output.mediaType === "image" ? <img src={resourceFileUrl(output.resourceId)} alt="本次回传产物预览" className="max-h-52 w-full object-contain" /> : <video src={resourceFileUrl(output.resourceId)} controls className="max-h-52 w-full" />}</div>}
                <label className="block space-y-1"><span className="text-xs font-medium">本集镜头</span><Select aria-label="选择回传镜头" className="w-full" disabled={busy || !output} loading={workspace.isFetching} value={shotId} placeholder="选择接收候选的镜头" options={(workspace.data?.shots || []).map(shot => ({ value: shot.id, label: `${shot.position + 1}. ${shot.title || "未命名镜头"}` }))} onChange={value => { setShotId(value); setError(undefined); }} /></label>
                {context.isFetching && <p role="status" className="text-sm text-muted-foreground">正在核对镜头版本与画布关联…</p>}
                {context.data && !context.data.context.linked && <p role="alert" className="text-sm text-muted-foreground">画布与本集的关联已解除，请在项目画布中重新关联后再回传。</p>}
                {failure ? <p role="alert" className="whitespace-pre-wrap break-words text-sm text-[var(--user-ink)]">{failure instanceof Error ? failure.message : "读取或回传失败，请重试"}</p> : null}
                {conflict && <Button onClick={() => { setError(undefined); void context.refetch(); }}>重新核对镜头版本</Button>}
            </div>
            <div className="flex shrink-0 justify-end gap-2 border-t border-border px-6 py-4"><Button disabled={busy} onClick={onClose}>取消</Button><Button type="primary" loading={busy} disabled={!prepared || context.isFetching || conflict} onClick={() => void confirm()}>确认回传候选</Button></div>
        </div>
    </AppModal>;
}
