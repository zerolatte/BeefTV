import type { ProjectDetail, ShotArtifact } from "@/services/api/projects";
import type { TimelineClip, TimelineProject } from "@/types/timeline";
import { resourceFileUrl } from "@/services/api/resources";
import { normalizeTimelineProject } from "./timeline-tracks";

export function productionOutputSize(aspectRatio: string) {
    const match = /^(\d+(?:\.\d+)?):(\d+(?:\.\d+)?)$/.exec(aspectRatio || "16:9");
    if (!match || Number(match[1]) <= 0 || Number(match[2]) <= 0) throw new Error("项目画面比例无效，请先检查项目设置");
    const ratio = Number(match[1]) / Number(match[2]);
    const even = (value: number) => Math.max(2, Math.round(value / 2) * 2);
    return ratio >= 1 ? { width: even(1080 * ratio), height: 1080 } : { width: 1080, height: even(1080 / ratio) };
}

export function productionClip(detail: ProjectDetail, artifact: ShotArtifact, durationMs: number): TimelineClip {
    const shot = detail.shots.find(item => item.id === artifact.shotId);
    if (!shot || !artifact.resourceId || !artifact.selected || artifact.needsReview) throw new Error("请先确认镜头视频定稿");
    return { id: crypto.randomUUID(), kind: "video", nodeId: `resource:${artifact.resourceId}`, trackId: "production-video", startMs: 0, durationMs,
        sourceStartMs: 0, sourceDurationMs: durationMs, title: shot.title, volume: 1,
        directMedia: { id: artifact.resourceId, kind: "video", title: shot.title, storageKey: `resource:${artifact.resourceId}`, url: resourceFileUrl(artifact.resourceId), durationMs },
        productionSource: { unitId: shot.unitId || "", shotId: shot.id, shotRevisionId: artifact.revisionId || "", artifactId: artifact.id, resourceId: artifact.resourceId, approvalRevision: artifact.approvalRevision || 0 },
    };
}

export function assembleProductionTimeline(timeline: TimelineProject, clips: TimelineClip[], aspectRatio: string): TimelineProject {
    if (timeline.clips.length) throw new Error("已有剪辑不会自动重建，请逐片段同步定稿");
    // 组装和重新载入共用轨道归一化，保证不刷新也能立即添加配音、音乐和字幕。
    return normalizeTimelineProject({
        ...timeline,
        tracks: [
            { id: "production-video", kind: "video", label: "镜头", order: 0 },
            ...timeline.tracks.filter(track => track.kind !== "video").map((track, index) => ({ ...track, order: index + 1 })),
        ],
        clips,
        output: { ...timeline.output, ...productionOutputSize(aspectRatio) },
    });
}

export function replaceProductionClip(timeline: TimelineProject, clipId: string, replacement: TimelineClip): TimelineProject {
    const old = timeline.clips.find(clip => clip.id === clipId);
    if (!old || !old.productionSource || old.productionSource.shotId !== replacement.productionSource?.shotId) throw new Error("请选择对应镜头片段");
    if ((old.sourceStartMs || 0) + old.durationMs > (replacement.sourceDurationMs || 0)) throw new Error("新素材不足以覆盖原裁剪区间，请先调整片段");
    return { ...timeline, clips: timeline.clips.map(clip => clip.id !== clipId ? clip : { ...old, nodeId: replacement.nodeId, directMedia: replacement.directMedia, sourceDurationMs: replacement.sourceDurationMs, productionSource: replacement.productionSource }) };
}
