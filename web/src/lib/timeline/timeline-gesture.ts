import type { TimelineClip } from "@/types/timeline";
import type { EditCommand } from "./editor-commands";
import { computeSnap } from "./timeline-snap";
import { quantizeTimelineMs } from "./timeline-time";

export type TimelineGestureOrigin = {
    mode: "move" | "trim-start" | "trim-end";
    originStartMs: number;
    originDurationMs: number;
    originSourceStartMs: number;
};

/** 以按下时的快照计算每帧手势；时间边界量化后再应用素材裁剪限制。 */
export function createTimelineGestureCommand(input: {
    clip: TimelineClip;
    origin: TimelineGestureOrigin;
    deltaMs: number;
    pxPerMs: number;
    playheadMs: number;
    clips: TimelineClip[];
    snapEnabled: boolean;
    minDurationMs: number;
}): EditCommand {
    const { clip, origin, deltaMs, minDurationMs } = input;
    const snap = (candidateMs: number) => computeSnap({
        candidateMs,
        playheadMs: input.playheadMs,
        clips: input.clips,
        excludeClipId: clip.id,
        pxPerMs: input.pxPerMs,
        thresholdPx: 8,
        enabled: input.snapEnabled,
    });

    if (origin.mode === "move") {
        const candidateMs = Math.max(0, quantizeTimelineMs(origin.originStartMs + deltaMs));
        const left = snap(candidateMs);
        const right = snap(candidateMs + origin.originDurationMs);
        const leftHit = left.targets.length > 0;
        const rightHit = right.targets.length > 0;
        const rightStartMs = Math.max(0, right.snappedMs - origin.originDurationMs);
        let startMs = candidateMs;
        // 未命中时距离为零，不能因此丢掉另一侧真正命中的吸附点。
        if (leftHit && rightHit) {
            startMs = Math.abs(rightStartMs - candidateMs) < Math.abs(left.snappedMs - candidateMs)
                ? rightStartMs : left.snappedMs;
        } else if (leftHit) startMs = left.snappedMs;
        else if (rightHit) startMs = rightStartMs;
        return { op: "moveClip", payload: { id: clip.id, startMs } };
    }

    const rightEdge = origin.originStartMs + origin.originDurationMs;
    const sourceDuration = clip.sourceDurationMs ?? 0;
    if (origin.mode === "trim-end") {
        const { snappedMs } = snap(rightEdge + deltaMs);
        let durationMs = Math.max(minDurationMs, snappedMs - origin.originStartMs);
        if (sourceDuration > 0) durationMs = Math.min(durationMs, sourceDuration - origin.originSourceStartMs);
        return { op: "trimClip", payload: { id: clip.id, durationMs } };
    }

    // 左裁剪保持右端不变；音视频不能越过源素材开头，否则源起点与时长会失配。
    const sourceBounded = clip.kind === "video" || clip.kind === "audio";
    const minStartMs = sourceBounded ? Math.max(0, origin.originStartMs - origin.originSourceStartMs) : 0;
    const maxStartMs = rightEdge - minDurationMs;
    const candidateMs = Math.max(minStartMs, Math.min(origin.originStartMs + deltaMs, maxStartMs));
    const { snappedMs } = snap(candidateMs);
    const startMs = Math.max(minStartMs, Math.min(snappedMs, maxStartMs));
    const sourceStartMs = Math.max(0, origin.originSourceStartMs + startMs - origin.originStartMs);
    return { op: "trimClip", payload: { id: clip.id, startMs, durationMs: rightEdge - startMs, sourceStartMs } };
}
