import { registerPlugin } from "@/lib/plugins/plugin-registry";
import type { PluginManifestV2, RegisteredPlugin } from "@/lib/plugins/plugin-types";
import { getEditorSlots, registerEditorSlot, unregisterEditorSlot, type EditorSlotRenderer } from "@/lib/plugins/editor-slot-registry";
import type { EditorSlotKind } from "@/lib/plugins/plugin-types";
import { isPlatformWorkspaceMode } from "@/services/workspace-mode";
import { EditorTimelinePanel } from "./editor-timeline-panel";
import { EditorPreviewMonitor } from "./editor-preview-monitor";
import { EditorSubtitleTools } from "./editor-subtitle-tools";
import { EditorInspector } from "./editor-inspector";
import { EditorAssetIngest } from "./editor-asset-ingest";
import { EditorTranscription } from "./editor-transcription";
import { EditorExport } from "./editor-export";
import { EditorAiAssistant } from "./editor-ai-assistant";

export const EDITOR_SHELL_PLUGIN_ID = "editor-shell";

const manifest: PluginManifestV2 = {
    apiVersion: "beeftv.plugin/v2",
    id: EDITOR_SHELL_PLUGIN_ID,
    name: "剪辑工作台",
    version: "0.1.0",
    description: "注册时间线、预览、检查器、素材、字幕、转写、导出和 AI 编辑八个工作台插槽。",
    author: "开源社区",
    surfaces: ["fullscreen"],
    permissions: ["timeline.read", "timeline.command", "export.run"],
    trusted: true,
    contributes: {
        editorSlots: [
            { slot: "timeline-panel", priority: 0 },
            { slot: "preview-renderer", priority: 0 },
            { slot: "inspector", priority: 0 },
            { slot: "asset-ingest", priority: 0 },
            { slot: "subtitle-tool", priority: 0 },
            { slot: "transcription-provider", priority: 0 },
            { slot: "export-renderer", priority: 0 },
            { slot: "ai-assistant", priority: 0 },
        ],
    },
};

export const editorShellPlugin: RegisteredPlugin = {
    manifest,
    editorSlots: manifest.contributes.editorSlots ?? [],
    setup: () => { syncBuiltinEditorSlots(isPlatformWorkspaceMode()); },
};

registerPlugin(editorShellPlugin);

const panels: Array<{ slot: EditorSlotKind; render: EditorSlotRenderer; platform: boolean }> = [
    { slot: "timeline-panel", render: () => <EditorTimelinePanel />, platform: true },
    { slot: "preview-renderer", render: () => <EditorPreviewMonitor />, platform: true },
    { slot: "inspector", render: () => <EditorInspector />, platform: true },
    { slot: "asset-ingest", render: () => <EditorAssetIngest />, platform: true },
    { slot: "subtitle-tool", render: () => <EditorSubtitleTools />, platform: true },
    { slot: "transcription-provider", render: () => <EditorTranscription />, platform: false },
    { slot: "export-renderer", render: () => <EditorExport />, platform: false },
    { slot: "ai-assistant", render: () => <EditorAiAssistant />, platform: false },
];

// 平台项目剪辑依赖这五个固定面板；通用执行器、转写和 AI 不随之开放。
export function syncBuiltinEditorSlots(platform: boolean): void {
    for (const panel of panels) {
        if (platform && !panel.platform) {
            unregisterEditorSlot(manifest.id, panel.slot);
        } else if (!getEditorSlots(panel.slot).some(slot => slot.pluginId === manifest.id)) {
            registerEditorSlot({ pluginId: manifest.id, slot: panel.slot, render: panel.render });
        }
    }
}

syncBuiltinEditorSlots(isPlatformWorkspaceMode());
