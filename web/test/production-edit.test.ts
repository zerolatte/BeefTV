import { describe, expect, test } from "bun:test";
import { assembleProductionTimeline, productionOutputSize, replaceProductionClip } from "../src/lib/timeline/production-edit";
import { createEditorCommandRegistry } from "../src/lib/timeline/editor-commands";
import type { TimelineClip, TimelineProject } from "@/types/timeline";

const clip: TimelineClip = { id: "one", kind: "video", nodeId: "old", trackId: "v", startMs: 500, durationMs: 2000, sourceStartMs: 1000, volume: 0.4, fadeInMs: 250,
    productionSource: { unitId: "u", shotId: "s", shotRevisionId: "r1", artifactId: "a1", resourceId: "old", approvalRevision: 1 } };
const timeline: TimelineProject = { version: 2, tracks: [], clips: [clip, { ...clip, id: "two", startMs: 2500 }], durationMs: 4500 };
describe("制作镜头返修", () => {
    test("空轨道初剪可以立即导入字幕和添加音频，无需刷新", () => {
        const video = { ...clip, trackId: "production-video" };
        const assembled = assembleProductionTimeline({ ...timeline, clips: [] }, [video], "16:9");
        const commands = createEditorCommandRegistry();
        const subtitled = commands.apply(assembled, { op: "rebuildSubtitleClips", payload: {
            nodeId: "imported-srt", entries: [{ index: 1, startMs: 500, endMs: 1500, text: "雨夜来信" }],
        } });
        const withAudio = commands.apply(subtitled, { op: "addClip", payload: { clip: {
            id: "music", kind: "audio", nodeId: "music-resource", trackId: assembled.tracks.find(track => track.kind === "audio")!.id,
            startMs: 0, durationMs: 2500,
        } } });
        expect(withAudio.clips.map(item => item.kind)).toEqual(["video", "subtitle", "audio"]);
        expect(withAudio.clips[0]).toBe(video);
        expect(withAudio.durationMs).toBe(2500);
    });
    test("组装保留已有辅助轨道的身份和状态，拒绝覆盖已有剪辑", () => {
        const initial: TimelineProject = { ...timeline, clips: [], tracks: [
            { id: "custom-audio", kind: "audio", label: "背景音乐", order: 2, muted: true },
            { id: "custom-subtitle", kind: "subtitle", label: "中文字幕", order: 3, locked: true },
        ] };
        const result = assembleProductionTimeline(initial, [{ ...clip, trackId: "production-video" }], "16:9");
        expect(result.tracks).toHaveLength(3);
        expect(result.tracks[1]).toMatchObject({ id: "custom-audio", muted: true });
        expect(result.tracks[2]).toMatchObject({ id: "custom-subtitle", locked: true });
        expect(initial.clips).toHaveLength(0);
        expect(() => assembleProductionTimeline(result, [], "16:9")).toThrow("已有剪辑不会自动重建");
    });
    test("全高清输出继承横竖屏及方形项目比例", () => {
        expect(productionOutputSize("16:9")).toEqual({ width: 1920, height: 1080 });
        expect(productionOutputSize("9:16")).toEqual({ width: 1080, height: 1920 });
        expect(productionOutputSize("1:1")).toEqual({ width: 1080, height: 1080 });
        expect(productionOutputSize("4:3")).toEqual({ width: 1440, height: 1080 });
    });
    test("仅替换所选素材并保留剪辑和其他片段", () => {
        const replacement = { ...clip, nodeId: "new", sourceDurationMs: 4000, productionSource: { ...clip.productionSource!, artifactId: "a2", resourceId: "new" } };
        const result = replaceProductionClip(timeline, "one", replacement);
        expect(result.clips[0]).toMatchObject({ startMs: 500, durationMs: 2000, sourceStartMs: 1000, volume: 0.4, fadeInMs: 250, nodeId: "new" });
        expect(result.clips[1]).toBe(timeline.clips[1]);
        expect(timeline.clips[0].nodeId).toBe("old");
    });
    test("拒绝短素材或其他镜头替换", () => {
        expect(() => replaceProductionClip(timeline, "one", { ...clip, sourceDurationMs: 2500 })).toThrow("不足");
        expect(() => replaceProductionClip(timeline, "one", { ...clip, sourceDurationMs: 4000, productionSource: { ...clip.productionSource!, shotId: "other" } })).toThrow("对应镜头");
    });
});
