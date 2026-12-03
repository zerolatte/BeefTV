import { describe, expect, test } from "bun:test";

import { createEditorCommandRegistry } from "../src/lib/timeline/editor-commands";
import { createTimelineGestureCommand, type TimelineGestureOrigin } from "../src/lib/timeline/timeline-gesture";
import { computeSnap } from "../src/lib/timeline/timeline-snap";
import { getTimelinePxPerMs } from "../src/lib/timeline/timeline-view";
import { createEditorStore } from "../src/stores/editor/editor-store";
import type { TimelineClip, TimelineProject } from "../src/types/timeline";

const clip: TimelineClip = {
    id: "shot-video", kind: "video", nodeId: "video", trackId: "video",
    startMs: 0, durationMs: 20_000, sourceStartMs: 0, sourceDurationMs: 20_000,
};
const base: TimelineProject = {
    version: 2, tracks: [{ id: "video", kind: "video", label: "镜头", order: 0 }],
    clips: [clip], durationMs: 20_000,
};
const registry = createEditorCommandRegistry();

function gesture(mode: TimelineGestureOrigin["mode"], deltaMs: number, overrides: Partial<Parameters<typeof createTimelineGestureCommand>[0]> = {}) {
    return createTimelineGestureCommand({
        clip, origin: { mode, originStartMs: 0, originDurationMs: 20_000, originSourceStartMs: 0 },
        deltaMs, pxPerMs: getTimelinePxPerMs(0.06), playheadMs: 0, clips: [clip],
        snapEnabled: true, minDurationMs: 10, ...overrides,
    });
}

describe("时间线整数毫秒合同", () => {
    for (const snapEnabled of [true, false]) {
        test(`6% 缩放拖动无目标命中，吸附${snapEnabled ? "开启" : "关闭"}仍保存整数`, () => {
            // 复现实际浏览器的分数像素与二进制浮点误差。
            const deltaMs = 57.5999755859375 / getTimelinePxPerMs(0.06);
            expect(Number.isInteger(deltaMs)).toBe(false);
            const next = registry.apply(base, gesture("move", deltaMs, { snapEnabled }));
            expect(next.clips[0].startMs).toBe(10_000);
            expect(next.durationMs).toBe(30_000);
            expect(base.clips[0].startMs).toBe(0);
        });
    }

    test("吸附到播放头与片段边缘使用同一整数位置", () => {
        const snapped = computeSnap({
            candidateMs: 14_000.2, playheadMs: 14_000.6, clips: [],
            pxPerMs: getTimelinePxPerMs(0.06), thresholdPx: 8, enabled: true,
        });
        expect(snapped).toEqual({ snappedMs: 14_001, targets: [{ ms: 14_001, kind: "playhead" }] });
        const target: TimelineClip = { ...clip, id: "next", startMs: 30_000, durationMs: 10_000 };
        const moved = registry.apply(base, gesture("move", 10_050.75, { clips: [clip, target] }));
        expect(moved.clips[0].startMs).toBe(10_000);
        expect(moved.clips[0].startMs + moved.clips[0].durationMs).toBe(target.startMs);
    });

    test("左右裁剪量化后保持右边缘与源素材边界", () => {
        const left = registry.apply(base, gesture("trim-start", 9_999.995761447484));
        expect(left.clips[0]).toMatchObject({ startMs: 10_000, durationMs: 10_000, sourceStartMs: 10_000 });
        expect(left.clips[0].startMs + left.clips[0].durationMs).toBe(20_000);
        expect(left.clips[0].sourceStartMs! + left.clips[0].durationMs).toBe(20_000);
        const right = registry.apply(base, gesture("trim-end", -9_999.995761447484));
        expect(right.clips[0]).toMatchObject({ startMs: 0, durationMs: 10_000, sourceStartMs: 0 });
        const extended = registry.apply(base, gesture("trim-end", 10_000.4));
        expect(extended.clips[0].durationMs).toBe(20_000);
    });

    test("视频移动后左裁剪不能越过源开头，已裁剪部分可以恢复", () => {
        const shifted = { ...clip, startMs: 10_000 };
        const shiftedBase = { ...base, clips: [shifted], durationMs: 30_000 };
        const clamped = registry.apply(shiftedBase, gesture("trim-start", -8_999.6, {
            clip: shifted, origin: { mode: "trim-start", originStartMs: 10_000, originDurationMs: 20_000, originSourceStartMs: 0 },
        }));
        expect(clamped.clips[0]).toMatchObject({ startMs: 10_000, durationMs: 20_000, sourceStartMs: 0 });
        const trimmed = { ...shifted, startMs: 15_000, sourceStartMs: 5_000, durationMs: 15_000 };
        const restored = registry.apply({ ...shiftedBase, clips: [trimmed] }, gesture("trim-start", -8_999.6, {
            clip: trimmed, origin: { mode: "trim-start", originStartMs: 15_000, originDurationMs: 15_000, originSourceStartMs: 5_000 },
        }));
        expect(restored.clips[0]).toMatchObject({ startMs: 10_000, durationMs: 20_000, sourceStartMs: 0 });
    });

    test("非鼠标命令也统一量化，分割两侧仍精确覆盖原区间", () => {
        const moved = registry.apply(base, { op: "moveClip", payload: { id: clip.id, startMs: 9_999.995761447484 } });
        expect(moved.clips[0].startMs).toBe(10_000);
        const trimmed = registry.apply(base, { op: "trimClip", payload: { id: clip.id, startMs: 1_000.4, durationMs: 18_999.6, sourceStartMs: 999.7 } });
        expect(trimmed.clips[0]).toMatchObject({ startMs: 1_000, durationMs: 19_000, sourceStartMs: 1_000 });
        const split = registry.apply(base, { op: "splitClip", payload: { id: clip.id, splitAtMs: 10_000.4 } });
        expect(split.clips.map(item => [item.startMs, item.durationMs, item.sourceStartMs])).toEqual([[0, 10_000, 0], [10_000, 10_000, 10_000]]);
        expect(() => registry.apply(base, { op: "trimClip", payload: { id: clip.id, durationMs: 0.4 } })).toThrow(/positive/);
        expect(() => registry.apply(base, { op: "moveClip", payload: { id: clip.id, startMs: -0.2 } })).toThrow(/non-negative/);
    });

    test("播放头、手势预览、撤销重做与保存正文全程使用相同毫秒", async () => {
        const saves: TimelineProject[] = [];
        const store = createEditorStore({ saveTimeline: async project => { saves.push(JSON.parse(JSON.stringify(project))); }, debounceMs: 60_000 });
        store.getState().load(base);
        store.getState().setTransportMs(12_345.67);
        expect(store.getState().transportMs).toBe(12_346);
        store.getState().previewGesture(gesture("move", 9_999.995761447484));
        expect(store.getState().project?.clips[0].startMs).toBe(10_000);
        expect(store.getState().history?.undoStack).toHaveLength(0);
        expect(saves).toHaveLength(0);
        store.getState().commitGesture();
        await store.getState().flushSave();
        expect(saves[0].clips[0].startMs).toBe(10_000);
        store.getState().undo();
        await store.getState().flushSave();
        expect(saves[1]).toEqual(base);
        store.getState().redo();
        await store.getState().flushSave();
        expect(saves[2]).toEqual(saves[0]);
        expect(store.getState().saveError).toBeNull();
        for (const saved of saves) {
            expect(Number.isInteger(saved.durationMs)).toBe(true);
            for (const item of saved.clips) {
                for (const value of [item.startMs, item.durationMs, item.sourceStartMs, item.sourceDurationMs]) {
                    expect(Number.isInteger(value)).toBe(true);
                }
            }
        }
    });
});
