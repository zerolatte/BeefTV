import { useEffect, useMemo, useState } from "react";
import { createEditorStore } from "@/stores/editor/editor-store";
import { normalizeTimelineProject } from "@/lib/timeline/timeline-tracks";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getUnitTimeline, saveUnitTimeline } from "@/services/api/project-production";
import { ApiError } from "@/services/api/request";
import type { TimelineProject } from "@/types/timeline";

export function useUnitEditor(projectId: string, unitId: string, scope: string) {
    const [loadError, setLoadError] = useState("");
    const [reload, setReload] = useState(0);
    const [draft, setDraft] = useState<TimelineProject | null>(null);
    const session = useMemo(() => {
        let revision = -1;
        const storage = localForageStorageForScope(scope);
        const key = `editor-timeline:${projectId}:${unitId}:draft`;
        let epoch = 0;
        const store = createEditorStore({ saveTimeline: async (timeline) => {
            const savingEpoch = epoch;
            await storage.setItem(key, JSON.stringify(timeline));
            if (revision < 0) throw new Error("时间线尚未从服务端加载，草稿仅保存在本地");
            let saved;
            try { saved = await saveUnitTimeline(projectId, unitId, timeline, revision); }
            catch (error) {
                if (savingEpoch === epoch && error instanceof ApiError && error.reason === "timeline_revision_conflict") setDraft(store.getState().project || timeline);
                throw error;
            }
            if (savingEpoch !== epoch) return;
            revision = saved.revision;
            const current = store.getState().project;
            if (current && current !== timeline) await storage.setItem(key, JSON.stringify(current));
            else await storage.removeItem(key);
        } });
        return { store, storage, key, setRevision: (value: number) => { revision = value; }, invalidate: () => { epoch += 1; } };
    }, [projectId, unitId, scope]);
    useEffect(() => {
        let cancelled = false;
        setLoadError("");
        setDraft(null);
        session.setRevision(-1);
        void (async () => {
            if (!unitId) { setLoadError("请先创建一集，再开始剪辑"); return; }
            try {
                const saved = await getUnitTimeline(projectId, unitId);
                const raw = await session.storage.getItem(session.key);
                if (cancelled) return;
                session.setRevision(saved.revision);
                session.store.getState().load(normalizeTimelineProject(saved.timeline || { version: 2, tracks: [], clips: [], durationMs: 0 }));
                if (raw) setDraft(normalizeTimelineProject(JSON.parse(raw)));
            } catch (error) {
                if (!cancelled) setLoadError(error instanceof Error ? error.message : "读取时间线失败");
            }
        })();
        return () => { cancelled = true; session.invalidate(); };
    }, [session, projectId, unitId, reload]);
    const restoreDraft = () => {
        if (!draft) return;
        session.store.getState().load(draft);
        session.store.setState({ isDirty: true });
        setDraft(null);
        void session.store.getState().flushSave();
    };
    const importLegacy = async () => {
        const raw = await session.storage.getItem(`editor-timeline:${projectId}`);
        if (!raw) throw new Error("没有找到旧版浏览器剪辑");
        setDraft(normalizeTimelineProject(JSON.parse(raw)));
    };
    const retry = async () => {
        // 重读前等待旧保存结束，防止较晚完成的写入覆盖新加载的版本号。
        await session.store.getState().flushSave();
        setReload(value => value + 1);
    };
    return { store: session.store, loadError, retry, draft, restoreDraft, importLegacy };
}
