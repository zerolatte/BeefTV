import { useState } from "react";
import { App, Button, Space } from "antd";
import { useEditorStoreContext } from "@/components/editor/editor-context";
import { getEditorCommandRegistry } from "@/lib/timeline/editor-commands";
import { assembleProductionTimeline, productionClip, replaceProductionClip } from "@/lib/timeline/production-edit";
import { getResource } from "@/services/api/resources";
import type { ProjectDetail } from "@/services/api/projects";
import type { TimelineProject } from "@/types/timeline";

// 制作替换作为一次编辑命令进入撤销历史，保留普通剪辑器的保存与撤销合同。
getEditorCommandRegistry().register("productionReplace", (state, payload) => {
    const value = payload as { expected: TimelineProject; next: TimelineProject };
    if (state !== value.expected) throw new Error("读取素材期间剪辑已变化，请重新操作");
    return value.next;
});

export function UnitEditorActions({ detail, unitId, importLegacy, loadError }: { detail: ProjectDetail; unitId: string; importLegacy: () => Promise<void>; loadError?: string }) {
    const editor = useEditorStoreContext();
    const { message } = App.useApp();
    const [busy, setBusy] = useState(false);
    const staleCount = (editor.project?.clips || []).filter(clip => {
        const source = clip.productionSource;
        if (!source || source.keepVersion) return false;
        return !detail.shotArtifacts.some(artifact => artifact.id === source.artifactId && artifact.selected && !artifact.needsReview && artifact.approvalRevision === source.approvalRevision);
    }).length;
    const act = async (kind: "assemble" | "replace" | "keep" | "legacy") => {
        if (busy || !editor.project) return;
        setBusy(true);
        try {
            if (kind === "legacy") { await importLegacy(); return; }
            const before = editor.project;
            let next = before;
            if (kind === "assemble") {
                if (before.clips.length) throw new Error("已有剪辑不会自动重建，请逐片段同步定稿");
                const shots = detail.shots.filter(shot => shot.unitId === unitId).sort((a, b) => a.position - b.position);
                if (!shots.length) throw new Error("本集尚无镜头");
                const clips = [];
                let cursor = 0;
                for (const shot of shots) {
                    const artifact = detail.shotArtifacts.find(item => item.shotId === shot.id && item.type === "video" && item.selected && !item.needsReview);
                    if (!artifact?.resourceId) throw new Error(`${shot.title} 尚未确认视频定稿`);
                    const resource = await getResource(artifact.resourceId);
                    if (!resource.durationMs) throw new Error(`${shot.title} 缺少真实媒体时长`);
                    const clip = productionClip(detail, artifact, resource.durationMs);
                    clip.startMs = cursor;
                    cursor += clip.durationMs;
                    clips.push(clip);
                }
                next = assembleProductionTimeline(before, clips, detail.project.aspectRatio);
            } else {
                const clip = before.clips.find(item => item.id === editor.selectedClipId);
                if (!clip?.productionSource) throw new Error("请先选择一个制作镜头片段");
                if (kind === "keep") next = { ...before, clips: before.clips.map(item => item.id !== clip.id ? item : { ...item, productionSource: { ...clip.productionSource!, keepVersion: true } }) };
                else {
                    const artifact = detail.shotArtifacts.find(item => item.shotId === clip.productionSource!.shotId && item.type === "video" && item.selected && !item.needsReview);
                    if (!artifact?.resourceId) throw new Error("镜头视频定稿尚未确认");
                    const resource = await getResource(artifact.resourceId);
                    if (!resource.durationMs) throw new Error("新素材缺少真实时长");
                    next = replaceProductionClip(before, clip.id, productionClip(detail, artifact, resource.durationMs));
                }
            }
            editor.dispatch({ op: "productionReplace", payload: { expected: before, next } });
        } catch (error) { message.error(error instanceof Error ? error.message : "操作失败"); }
        finally { setBusy(false); }
    };
    return <Space wrap>
        <Button disabled={!editor.project || busy} onClick={() => void act("assemble")}>按定稿组装初剪</Button>
        <Button disabled={!editor.selectedClipId || busy} onClick={() => void act("replace")}>同步所选镜头定稿</Button>
        <Button disabled={!editor.selectedClipId || busy} onClick={() => void act("keep")}>确认保留所选版本</Button>
        <Button disabled={!editor.project || busy} onClick={() => void act("legacy")}>导入旧浏览器剪辑</Button>
        <span role="status">{loadError ? "读取失败，请重新读取" : editor.saveError ? `保存失败，草稿保留：${editor.saveError}` : editor.saving ? "正在保存" : editor.isDirty ? "仅本地草稿" : editor.project ? "已与服务端同步" : "正在读取"}</span>
        {staleCount > 0 && <span role="alert">{staleCount} 个片段使用旧定稿或待复核版本，请同步或确认保留。</span>}
    </Space>;
}
