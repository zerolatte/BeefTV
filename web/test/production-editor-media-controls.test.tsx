import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { create } from "zustand";
import { EditorStoreProvider } from "@/components/editor/editor-context";
import { EditorInspector } from "@/lib/plugins/builtin/editor/editor-inspector";
import { EditorTimelinePanel } from "@/lib/plugins/builtin/editor/editor-timeline-panel";
import { createEditorStore } from "@/stores/editor/editor-store";
import type { TimelineProject } from "@/types/timeline";

function makeStore() {
    const store = createEditorStore();
    store.getState().load({ version: 2, durationMs: 5000, tracks: [{ id: "video", kind: "video", label: "视频", order: 0 }], clips: [{ id: "clip", kind: "video", title: "雨夜来信镜头", nodeId: "resource:fixed-video", trackId: "video", startMs: 0, durationMs: 5000, volume: 0.65 }] } as TimelineProject);
    store.getState().selectClip("clip");
    return store;
}

function render(store: ReturnType<typeof makeStore>, children: React.ReactNode) {
    const snapshot = create(() => store.getState());
    return renderToStaticMarkup(<EditorStoreProvider store={snapshot} host={{ projectId: "project", assets: [], refreshAssets: async () => [] }}>{children}</EditorStoreProvider>);
}

test("视频检查器展示可访问音量输入并保留当前百分比", () => {
    const html = render(makeStore(), <EditorInspector />);
    expect(html).toContain('aria-label="音量"');
    expect(html).toContain('type="range"');
    expect(html).toContain('value="0.65"');
    expect(html).toContain("65%");
});

test("时间线片段使用已保存名称，不将资源键显示为标题", () => {
    const html = render(makeStore(), <EditorTimelinePanel />);
    expect(html).toContain("雨夜来信镜头");
    expect(html).not.toContain("resource:fixed-video");
});

test("视频音量使用统一命令并支持撤销", () => {
    const store = makeStore();
    store.getState().dispatch({ op: "setClipProperty", payload: { id: "clip", patch: { volume: 0.35 } } });
    expect(store.getState().project?.clips[0].volume).toBe(0.35);
    expect(store.getState().isDirty).toBe(true);
    store.getState().undo();
    expect(store.getState().project?.clips[0].volume).toBe(0.65);
});
