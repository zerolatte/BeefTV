import { useState } from "react";
import { App, Button } from "antd";
import { useNavigate } from "react-router";
import { getProjectUnitWorkspace } from "@/services/api/projects";
import { upsertProjectChapterStoryboard } from "@/lib/canvas/project-chapter-storyboard";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { CanvasProductionReturnModal } from "./canvas-production-return-modal";

export function ProductionProjectionActions({ nodeId, unitId }: { nodeId: string; unitId: string }) {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [busy, setBusy] = useState(false);
    const [returnOpen, setReturnOpen] = useState(false);
    const canvas = useCanvasStore(state => state.projects.find(project => project.nodes.some(node => node.id === nodeId)));
    const refresh = async () => {
        if (!canvas?.projectId || busy) return;
        setBusy(true);
        try {
            const workspace = await getProjectUnitWorkspace(canvas.projectId, unitId);
            const current = useCanvasStore.getState().projects.find(project => project.id === canvas.id);
            if (!current || current.projectId !== canvas.projectId) return;
            const projection = upsertProjectChapterStoryboard(current.nodes, current.connections, { unit: workspace.unit, shots: workspace.shots, revisions: workspace.shotRevisions });
            useCanvasStore.getState().updateProject(current.id, { nodes: projection.nodes, connections: projection.connections });
            message.success("分镜投影已刷新");
        } catch (error) { message.error(error instanceof Error ? error.message : "刷新分镜失败"); }
        finally { setBusy(false); }
    };
    return <div data-canvas-no-zoom className="flex shrink-0 flex-wrap items-center gap-2 px-4 py-1">
        <span className="text-xs">镜头正文在制片页编辑</span>
        <Button size="small" disabled={!canvas?.projectId} onClick={() => navigate(`/projects/${canvas!.projectId}/workflow/${unitId}/storyboard`)}>编辑镜头正文</Button>
        <Button size="small" loading={busy} disabled={!canvas?.projectId} onClick={() => void refresh()}>刷新分镜投影</Button>
        <Button size="small" disabled={!canvas?.projectId} onClick={() => setReturnOpen(true)}>回传生成产物</Button>
        {returnOpen && canvas?.projectId && <CanvasProductionReturnModal key={`${canvas.id}:${unitId}`} canvas={canvas} unitId={unitId} onClose={() => setReturnOpen(false)} />}
    </div>;
}
