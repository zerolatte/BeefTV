import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Input, Select, Space } from "antd";
import { listWorkspaceCanvasProjectsPage } from "@/services/api/workspace-data";
import { linkCanvasUnit, type ProjectUnit } from "@/services/api/projects";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";

export function LinkExistingCanvas({ projectId, units, onLinked }: { projectId: string; units: ProjectUnit[]; onLinked: () => void }) {
    const { message } = App.useApp();
    const [search, setSearch] = useState("");
    const [page, setPage] = useState(1);
    const [canvasId, setCanvasId] = useState<string>();
    const [unitId, setUnitId] = useState<string>();
    const [busy, setBusy] = useState(false);
    const query = useQuery({ queryKey: ["link-existing-canvas", search, page], queryFn: ({ signal }) => listWorkspaceCanvasProjectsPage({ page, pageSize: 20, query: search, signal }) });
    const link = async () => {
        if (!canvasId || !unitId || busy) return;
        setBusy(true);
        try {
            await linkCanvasUnit(projectId, { canvasId, unitId, role: "storyboard" });
            useCanvasStore.getState().updateProject(canvasId, { projectId });
            setCanvasId(undefined);
            onLinked();
            message.success("画布已关联所选集");
        } catch (error) { message.error(error instanceof Error ? error.message : "关联失败"); }
        finally { setBusy(false); }
    };
    return <Space wrap className="mb-4">
        <Input.Search aria-label="搜索已有画布" placeholder="搜索已有画布" onSearch={value => { setSearch(value); setPage(1); setCanvasId(undefined); }} style={{ width: 200 }} />
        <Select aria-label="选择已有画布" placeholder="选择已有画布" value={canvasId} onChange={setCanvasId} loading={query.isFetching} style={{ width: 220 }} options={(query.data?.projects || []).map(canvas => ({ value: canvas.id, label: canvas.title, disabled: Boolean(canvas.projectId && canvas.projectId !== projectId) }))} />
        <Button disabled={page <= 1} onClick={() => setPage(value => value - 1)}>上一页</Button>
        <Button disabled={!query.data?.hasMore} onClick={() => setPage(value => value + 1)}>下一页</Button>
        <Select aria-label="关联至哪一集" placeholder="选择集" value={unitId} onChange={setUnitId} style={{ width: 160 }} options={units.map(unit => ({ value: unit.id, label: unit.title }))} />
        <Button disabled={!canvasId || !unitId} loading={busy} onClick={() => void link()}>关联已有画布</Button>
        {query.isError && <span role="alert">画布读取失败，请重试搜索</span>}
    </Space>;
}
