import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Form, Select } from "antd";
import { ImageSizePicker } from "@/components/image-size-picker";
import { ModelPicker } from "@/components/model-picker";
import { PaginationBar } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { imageResolutionUsesQuality } from "@/lib/image-size-presets";
import { modelCapabilityConfigFor, normalizeImageValue } from "@/lib/model-capabilities";
import { normalizeTaskOutcome } from "@/lib/task-outcome";
import { prepareBackendGenerationTask } from "@/services/api/generation-task";
import { splitGenerationProviderConfig } from "@/services/api/generation-provider-config";
import { ApiError, getTransportFailureKind } from "@/services/api/request";
import { recoverTask } from "@/services/api/task-center";
import {
    cancelAssetGenerationBatch, confirmAssetGenerationBatch, getAssetGenerationBatch, listAssetGenerationBatches,
    prepareAssetGenerationBatch, requoteAssetGenerationBatch, type AssetGenerationBatch, type AssetSelection,
} from "@/services/api/project-asset-generation";
import type { Project } from "@/services/api/projects";
import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { initialWorkbenchModel } from "./workflow-model-selection";
import { assetBatchHasActiveTasks, assetBatchLabel, ProjectAssetGenerationReceipt } from "./project-asset-generation-receipt";
import { formatTime } from "./shared";

type GenerationRequest = { selection: AssetSelection; count: number; regenerateExisting: boolean };

export function useProjectAssetGeneration(project: Project) {
    const queryClient = useQueryClient();
    const [request, setRequest] = useState<GenerationRequest | null>(null);
    const [batchId, setBatchId] = useState("");
    const [historyOpen, setHistoryOpen] = useState(false);
    const [historyPage, setHistoryPage] = useState(1);
    const batchesQuery = useQuery({
        queryKey: ["project", project.id, "asset-generation-batches", historyPage],
        queryFn: () => listAssetGenerationBatches(project.id, historyPage),
        refetchInterval: (query) => query.state.data?.activeAssetIds?.length || query.state.data?.items.some(assetBatchHasActiveTasks) ? 4000 : false,
    });
    const batches = batchesQuery.data?.items || [];
    const readySignature = batches.flatMap((batch) => batch.items.filter((item) => normalizeTaskOutcome(item.task?.outcome)?.phase === "ready").map((item) => item.taskId)).sort().join(",");
    const activeSignature = (batchesQuery.data?.activeAssetIds || []).slice().sort().join(",");
    const previousActive = useRef(activeSignature);
    useEffect(() => {
        const activityChanged = previousActive.current !== activeSignature;
        previousActive.current = activeSignature;
        if (!readySignature && !activityChanged) return;
        void queryClient.invalidateQueries({ queryKey: ["project", project.id, "assets"] });
        void queryClient.invalidateQueries({ queryKey: ["project", project.id, "asset-versions"] });
    }, [activeSignature, project.id, queryClient, readySignature]);
    useEffect(() => { setRequest(null); setBatchId(""); setHistoryOpen(false); setHistoryPage(1); }, [project.id]);
    const generatingAssetIds = new Set(batchesQuery.data?.activeAssetIds || []);
    return {
        request, batchId, historyOpen, historyPage, batchesQuery, generatingAssetIds,
        open: (selection: AssetSelection, count: number, regenerateExisting = false) => setRequest({ selection, count, regenerateExisting }),
        closeRequest: () => setRequest(null),
        showBatch: (id: string) => { setRequest(null); setHistoryOpen(false); setBatchId(id); },
        closeBatch: () => setBatchId(""),
        openHistory: () => { setHistoryPage(1); setHistoryOpen(true); },
        closeHistory: () => setHistoryOpen(false),
        setHistoryPage,
    };
}

export function ProjectAssetGenerationDialogs({ project, controller, onOpenAsset }: {
    project: Project;
    controller: ReturnType<typeof useProjectAssetGeneration>;
    onOpenAsset: (id: string) => void;
}) {
    return <>
        {controller.request ? <AssetGenerationPrepareModal key={project.id} project={project} request={controller.request} onClose={controller.closeRequest} onPrepared={controller.showBatch} /> : null}
        {controller.batchId ? <AssetGenerationBatchModal key={`${project.id}:${controller.batchId}`} projectId={project.id} batchId={controller.batchId} onClose={controller.closeBatch} onOpenAsset={onOpenAsset} /> : null}
        <AppModal flush title="资产生成记录" classNames={{ header: "sr-only" }} footer={null} open={controller.historyOpen} onCancel={controller.closeHistory} width={760} className="project-asset-dialog">
            <div className="project-asset-dialog-shell">
                <header><h2>资产生成记录</h2></header>
                <div className="project-asset-dialog-body">
                    {controller.batchesQuery.isError ? <p role="alert">{controller.batchesQuery.error.message}</p> : null}
                    {controller.batchesQuery.isLoading ? <p>正在读取生成记录…</p> : null}
                    {!controller.batchesQuery.isLoading && !controller.batchesQuery.isError && !controller.batchesQuery.data?.items.length ? <p>还没有资产生成记录</p> : null}
                    <ul className="project-asset-generation-items">{controller.batchesQuery.data?.items.map((batch) => <li key={batch.id}><div className="project-asset-receipt-heading"><strong>{batch.items.length} 项资产 · {assetBatchLabel(batch)}</strong><Button onClick={() => controller.showBatch(batch.id)}>查看回执</Button></div><p className="project-asset-muted">{formatTime(batch.createdAt)} · 预计 {batch.totalCredits} 积分</p></li>)}</ul>
                </div>
                <footer><PaginationBar current={controller.historyPage} pageSize={10} total={controller.batchesQuery.data?.total || 0} pageSizeOptions={[10]} itemLabel="批" onChange={controller.setHistoryPage} /></footer>
            </div>
        </AppModal>
    </>;
}

function AssetGenerationPrepareModal({ project, request, onClose, onPrepared }: { project: Project; request: GenerationRequest; onClose: () => void; onPrepared: (batchId: string) => void }) {
    const client = useQueryClient();
    const config = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const [model, setModel] = useState(() => initialWorkbenchModel(config, project.defaultImageModel, "image"));
    const initialProfile = modelCapabilityConfigFor(config, model).image;
    const [size, setSize] = useState(() => initialProfile ? normalizeImageValue(initialProfile, { size: project.aspectRatio || config.size, quality: config.quality, count: "1" }).size : project.aspectRatio || config.size || "1:1");
    const [quality, setQuality] = useState(() => initialProfile ? normalizeImageValue(initialProfile, { size: project.aspectRatio || config.size, quality: config.quality, count: "1" }).quality : config.quality || "auto");
    const [regenerateExisting, setRegenerateExisting] = useState(request.regenerateExisting);
    const operationId = useRef(crypto.randomUUID());
    const preparedInput = useRef<Parameters<typeof prepareAssetGenerationBatch>[1] | null>(null);
    const mounted = useRef(true);
    useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
    const profile = modelCapabilityConfigFor(config, model).image;
    const changeModel = (next: string) => {
        setModel(next);
        const nextProfile = modelCapabilityConfigFor(config, next).image;
        if (!nextProfile) return;
        const normalized = normalizeImageValue(nextProfile, { size, quality, count: "1" });
        setSize(normalized.size);
        setQuality(normalized.quality);
    };
    const prepare = useMutation({
        mutationFn: async () => {
            if (!preparedInput.current) {
                const generationConfig = { ...config, model, imageModel: model, size, quality, count: "1" };
                if (!isAiConfigReady(generationConfig, model)) throw new Error("请先在设置中配置可用的图片模型");
                const task = await prepareBackendGenerationTask({ projectId: project.id, mode: "image", prompt: "项目资产设定图", config: generationConfig });
                if (!task.model || !task.input?.config) throw new Error("模型生成参数不完整，请重新选择模型");
                const { provider } = splitGenerationProviderConfig(task.input.config as Record<string, unknown>);
                preparedInput.current = { operationId: operationId.current, selection: request.selection, model: task.model, logicalModelId: task.logicalModelId, config: provider, capabilityOptions: task.input.capabilityOptions as Record<string, unknown> | undefined, regenerateExisting };
            }
            return prepareAssetGenerationBatch(project.id, preparedInput.current!);
        },
        onSuccess: (batch) => {
            void client.invalidateQueries({ queryKey: ["project", project.id, "asset-generation-batches"] });
            if (mounted.current) onPrepared(batch.id);
        },
        onError: (error) => {
            // 网络结果不明时保留同一操作与冻结参数，重试只查询原准备结果。
            if (error instanceof ApiError && error.status && error.status < 500 && !getTransportFailureKind(error)) {
                preparedInput.current = null;
                operationId.current = crypto.randomUUID();
            }
        },
    });
    const frozen = prepare.isPending || Boolean(preparedInput.current);
    return <AppModal flush title={request.count === 1 ? "生成资产图片" : "批量生成资产图片"} classNames={{ header: "sr-only" }} footer={null} open onCancel={onClose} width={760} className="project-asset-dialog">
        <div className="project-asset-dialog-shell">
            <header><h2>{request.count === 1 ? "生成资产图片" : "批量生成资产图片"}</h2><p>已选 {request.count} 项，每项生成 1 张；角色生成三视图，场景和道具生成设定图。</p></header>
            <div className="project-asset-dialog-body">
                <Form layout="vertical" disabled={frozen}>
                    <Form.Item label="图片模型"><div aria-disabled={frozen} style={frozen ? { pointerEvents: "none" } : undefined}><ModelPicker config={config} value={model} onChange={changeModel} capability="image" fullWidth requirements={{ capability: "image", input: { textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 } }} /></div></Form.Item>
                    {profile?.quality.supported && !imageResolutionUsesQuality(profile) ? <Form.Item label="生成画质"><Select value={quality} onChange={setQuality} options={profile.quality.values.map((value) => ({ value, label: value }))} /></Form.Item> : null}
                    {profile ? <div aria-disabled={frozen} style={frozen ? { pointerEvents: "none" } : undefined}><ImageSizePicker profile={profile} size={size} quality={quality} onChange={(nextSize, nextQuality) => { setSize(nextSize); if (nextQuality) setQuality(nextQuality); }} /></div> : null}
                    <Checkbox checked={regenerateExisting} disabled={frozen} onChange={(event) => setRegenerateExisting(event.target.checked)}>已有图片也生成新版本</Checkbox>
                    <p className="project-asset-muted">默认只补齐缺图资产。下一步会列出每项结果和总报价，确认后开始生成。</p>
                </Form>
                {prepare.isError ? <p role="alert" className="project-asset-error">{prepare.error.message}{preparedInput.current ? "。可重试查询本次准备结果。" : ""}</p> : null}
            </div>
            <footer><Button onClick={onClose}>关闭</Button><Button type="primary" loading={prepare.isPending} disabled={!model} onClick={() => prepare.mutate()}>{preparedInput.current ? "查询本次报价" : "预览报价"}</Button></footer>
        </div>
    </AppModal>;
}

function AssetGenerationBatchModal({ projectId, batchId, onClose, onOpenAsset }: { projectId: string; batchId: string; onClose: () => void; onOpenAsset: (id: string) => void }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const key = ["project", projectId, "asset-generation-batch", batchId];
    const query = useQuery({ queryKey: key, queryFn: () => getAssetGenerationBatch(projectId, batchId), refetchInterval: (state) => state.state.data && assetBatchHasActiveTasks(state.state.data) ? 3000 : false });
    const batch = query.data;
    const update = (value: AssetGenerationBatch) => {
        client.setQueryData(key, value);
        void client.invalidateQueries({ queryKey: ["project", projectId, "asset-generation-batches"] });
    };
    const action = useMutation({
        mutationFn: (kind: "confirm" | "cancel" | "requote") => kind === "confirm" ? confirmAssetGenerationBatch(projectId, batchId, batch!.revision) : kind === "cancel" ? cancelAssetGenerationBatch(projectId, batchId) : requoteAssetGenerationBatch(projectId, batchId),
        onSuccess: update,
        onError: () => { void query.refetch(); },
    });
    const recover = useMutation({
        mutationFn: (taskId: string) => recoverTask(taskId),
        onSuccess: () => { void query.refetch(); message.success("已继续取回原任务"); },
    });
    const readySignature = batch?.items.filter((item) => normalizeTaskOutcome(item.task?.outcome)?.phase === "ready").map((item) => item.taskId).sort().join(",") || "";
    useEffect(() => {
        if (!readySignature) return;
        void client.invalidateQueries({ queryKey: ["project", projectId, "assets"] });
        void client.invalidateQueries({ queryKey: ["project", projectId, "asset-versions"] });
    }, [client, projectId, readySignature]);
    const pending = batch?.items.some((item) => item.state === "pending");
    const awaiting = batch?.state === "awaiting_confirmation" || batch?.state === "paused";
    return <AppModal flush title="资产生成回执" classNames={{ header: "sr-only" }} footer={null} open onCancel={onClose} width={800} className="project-asset-dialog">
        <div className="project-asset-dialog-shell">
            <header><h2>资产生成回执</h2>{batch ? <p>本批预计 {batch.totalCredits} 积分{awaiting ? `，待受理 ${batch.remainingCredits} 积分` : ""}。已受理任务会在后台继续，刷新后可从生成记录查看。</p> : null}</header>
            <div className="project-asset-dialog-body">
                {query.isLoading ? <p>正在读取批次…</p> : null}
                {query.isError || action.isError || recover.isError ? <p role="alert" className="project-asset-error">{query.error?.message || action.error?.message || recover.error?.message}</p> : null}
                {batch ? <ProjectAssetGenerationReceipt batch={batch} recoveringTaskId={recover.isPending ? recover.variables : undefined} onRecover={(id) => recover.mutate(id)} onOpenAsset={(id) => { onClose(); onOpenAsset(id); }} /> : null}
            </div>
            <footer>
                <Button onClick={onClose}>关闭</Button>
                <Button loading={query.isFetching} onClick={() => { void query.refetch(); }}>刷新回执</Button>
                {pending && batch?.state !== "cancelled" ? <Button disabled={action.isPending} onClick={() => action.mutate("cancel")}>取消剩余</Button> : null}
                {awaiting && pending ? <><Button disabled={action.isPending} onClick={() => action.mutate("requote")}>更新报价</Button><Button type="primary" loading={action.isPending && action.variables === "confirm"} disabled={action.isPending && action.variables !== "confirm"} onClick={() => action.mutate("confirm")}>确认生成（{batch?.remainingCredits} 积分）</Button></> : null}
            </footer>
        </div>
    </AppModal>;
}
