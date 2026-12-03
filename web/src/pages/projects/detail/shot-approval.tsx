import { useState } from "react";
import { App, Button, Space, Tag } from "antd";
import type { ProjectShot, ShotArtifact } from "@/services/api/projects";
import { approveShot } from "@/services/api/project-production";

export function ShotApprovalActions({ projectId, shot, artifact, onRefresh }: { projectId: string; shot: ProjectShot; artifact?: ShotArtifact; onRefresh: () => Promise<void> }) {
    const { message } = App.useApp();
    const [busy, setBusy] = useState(false);
    if (!artifact?.resourceId) return null;
    const update = async (revoke: boolean) => {
        if (busy) return;
        setBusy(true);
        try {
            await approveShot(projectId, shot.id, artifact.type, { artifactId: revoke ? "" : artifact.id, shotRevisionId: shot.currentRevisionId || "", expectedRevision: artifact.approvalRevision || 0 });
            await onRefresh();
            message.success(revoke ? "已撤销定稿，剪辑仍保留原素材" : "已定稿，已有剪辑需显式同步");
        } catch (error) { message.error(error instanceof Error ? error.message : "定稿保存失败"); }
        finally { setBusy(false); }
    };
    return <Space wrap>
        {artifact.selected ? <Tag color={artifact.needsReview ? "warning" : "success"}>{artifact.needsReview ? "定稿待复核" : "已定稿"}</Tag> : <Tag>候选</Tag>}
        {(!artifact.selected || artifact.needsReview) && <Button loading={busy} onClick={() => void update(false)}>{artifact.needsReview ? "确认继续使用" : "设为定稿"}</Button>}
        {artifact.selected && <Button loading={busy} onClick={() => void update(true)}>撤销定稿</Button>}
    </Space>;
}
