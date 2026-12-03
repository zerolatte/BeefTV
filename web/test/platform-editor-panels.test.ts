import { afterEach, expect, test } from "bun:test";
import { EDITOR_SHELL_PLUGIN_ID } from "@/lib/plugins/builtin/editor/editor-shell";
import { getEditorSlots } from "@/lib/plugins/editor-slot-registry";
import { syncActiveClientPlugins } from "@/lib/plugins/plugin-client-loader";
import { pluginMayRenderEditorSlot } from "@/lib/plugins/plugin-permission-check";
import { disposePluginContributions } from "@/lib/plugins/slot-registry";
import { registerPlugin, unregisterPlugin } from "@/lib/plugins/plugin-registry";
import type { EditorSlotKind } from "@/lib/plugins/plugin-types";
import { setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import { usePluginStore } from "@/stores/use-plugin-store";

const original = usePluginStore.getState();
const essential: EditorSlotKind[] = ["timeline-panel", "preview-renderer", "inspector", "asset-ingest", "subtitle-tool"];
const restricted: EditorSlotKind[] = ["transcription-provider", "export-renderer", "ai-assistant"];
const ownSlots = (kind: EditorSlotKind) => getEditorSlots(kind).filter(slot => slot.pluginId === EDITOR_SHELL_PLUGIN_ID);

afterEach(() => {
    setWorkspaceCapabilitySnapshot(null);
    usePluginStore.setState({ installations: original.installations, runtimeStatuses: original.runtimeStatuses, pluginStates: original.pluginStates });
    unregisterPlugin("disabled-panel-probe");
    syncActiveClientPlugins();
});

test("平台无插件安装记录仍能恢复必要剪辑面板，且不开放AI转写和通用导出", () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "platform", capabilities: { localAssets: true, providerCalls: true } });
    usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
    disposePluginContributions(EDITOR_SHELL_PLUGIN_ID);
    expect(essential.every(slot => ownSlots(slot).length === 0)).toBe(true);
    syncActiveClientPlugins();
    for (const slot of essential) {
        expect(ownSlots(slot)).toHaveLength(1);
        expect(pluginMayRenderEditorSlot(EDITOR_SHELL_PLUGIN_ID, slot).allowed).toBe(true);
    }
    const identities = essential.map(slot => ownSlots(slot)[0].id);
    usePluginStore.getState().setEnabled(EDITOR_SHELL_PLUGIN_ID, false);
    syncActiveClientPlugins(EDITOR_SHELL_PLUGIN_ID);
    expect(essential.map(slot => ownSlots(slot)[0].id)).toEqual(identities);
    for (const slot of restricted) expect(ownSlots(slot)).toHaveLength(0);
});

test("平台内置面板保留不会启用其他停用插件", () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "platform", capabilities: { localAssets: true, providerCalls: true } });
    let activations = 0;
    registerPlugin({ manifest: { apiVersion: "beeftv.plugin/v2", id: "disabled-panel-probe", name: "停用插件", version: "1.0.0", description: "测试", permissions: [], contributes: {} }, setup: () => { activations++; } });
    usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
    syncActiveClientPlugins();
    expect(activations).toBe(0);
    expect(ownSlots("timeline-panel")).toHaveLength(1);
});

test("本地禁用后再次启用内置剪辑器能够重新注册面板", () => {
    setWorkspaceCapabilitySnapshot(null);
    usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
    syncActiveClientPlugins();
    expect(ownSlots("timeline-panel")).toHaveLength(0);
    usePluginStore.getState().setEnabled(EDITOR_SHELL_PLUGIN_ID, true);
    for (const slot of [...essential, ...restricted]) expect(ownSlots(slot)).toHaveLength(1);
    usePluginStore.getState().setEnabled(EDITOR_SHELL_PLUGIN_ID, false);
    for (const slot of [...essential, ...restricted]) expect(ownSlots(slot)).toHaveLength(0);
});
