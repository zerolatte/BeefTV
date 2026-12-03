import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Space } from "antd";
import { useEditorStoreApi, useEditorStoreContext } from "@/components/editor/editor-context";
import { createProjectDelivery, getUnitTimeline, listProjectDeliveries } from "@/services/api/project-production";
import { resourceFileUrl } from "@/services/api/resources";
import { http } from "@/services/api/request";
import type { GenerationTask } from "@/services/api/task-center";

export function UnitDelivery({ projectId, unitId }: { projectId: string; unitId: string }) {
    const editor = useEditorStoreContext();
    const store = useEditorStoreApi();
    const { message } = App.useApp();
    const [busy, setBusy] = useState(false);
    const operation = useRef<string>("");
    const query = useQuery({ queryKey: ["project-deliveries", projectId, unitId], enabled: Boolean(unitId), queryFn: async () => {
        const result = await listProjectDeliveries(projectId, unitId);
        return Promise.all(result.deliveries.map(async row => ({ ...row, task: row.taskId ? await http.get<GenerationTask>(`/tasks/${encodeURIComponent(row.taskId)}`) : undefined })));
    }, refetchInterval: query => query.state.data?.some(row => !row.taskId || row.task?.status === "queued" || row.task?.status === "running") ? 3000 : false });
    const create = async () => {
        if (busy) return;
        setBusy(true);
        try {
            await editor.flushSave();
            if (store.getState().isDirty || store.getState().saveError) throw new Error("请先确认剪辑已保存到服务端");
            const saved = await getUnitTimeline(projectId, unitId);
            operation.current ||= crypto.randomUUID();
            await createProjectDelivery(projectId, unitId, operation.current, saved.revision);
            operation.current = "";
            await query.refetch();
            message.success("交付任务已受理，关闭页面后继续执行");
        } catch (error) { message.error(error instanceof Error ? error.message : "交付创建失败"); }
        finally { setBusy(false); }
    };
    return <div className="flex h-full flex-col gap-3 overflow-y-auto p-3">
        <Button type="primary" loading={busy} disabled={!editor.project || !unitId} onClick={() => void create()}>生成本集成片与素材包</Button>
        <p>交付包含 MP4、已有字幕和本次采用的素材，渲染与打包不扣积分。</p>
        {query.isError && <p role="alert">交付记录读取失败，请重试。</p>}
        {(query.data || []).map(row => <div key={row.id} className="flex flex-col gap-2">
            <span>剪辑修订 {row.timelineRevision} · {row.task?.stage || "等待受理"} {row.task?.progress || 0}%</span>
            {row.task?.error && <span role="alert">{row.task.error}</span>}
            {!row.taskId && <Button disabled={busy} onClick={() => {
                setBusy(true);
                void createProjectDelivery(projectId, unitId, row.operationId, row.timelineRevision)
                    .then(() => query.refetch())
                    .catch(error => message.error(error.message))
                    .finally(() => setBusy(false));
            }}>继续受理本次交付</Button>}
            {row.task?.outcome?.phase === "failed" && row.task.outcome.regenerate === "allowed" && <Button onClick={() => void http.post(`/projects/${encodeURIComponent(projectId)}/units/${encodeURIComponent(unitId)}/deliveries/${encodeURIComponent(row.id)}/retry`, {}).then(() => query.refetch()).catch(error => message.error(error.message))}>恢复本次交付</Button>}
            {row.task?.status === "succeeded" && row.packageResourceId && <Space wrap>
                <a href={resourceFileUrl(row.videoResourceId)} download>下载 MP4</a>
                {row.subtitleResourceId && <a href={resourceFileUrl(row.subtitleResourceId)} download>下载 SRT</a>}
                <a href={resourceFileUrl(row.packageResourceId)} download>下载素材包</a>
            </Space>}
        </div>)}
    </div>;
}
