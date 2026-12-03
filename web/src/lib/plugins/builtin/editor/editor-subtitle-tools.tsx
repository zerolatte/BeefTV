// SRT 导入导出（复用 srt-parser）+ 「从节点重建字幕片段」命令（快照契约：
// 节点 subtitleEntries 权威 → 重建时间线字幕快照，替换过期快照，单向显式同步）。
// 时间线字幕片段是节点字幕的只读快照；AI 高亮只写权威节点字幕。
// 当前预览不渲染字幕高亮，因此本工具不重复发起 AI 请求，避免产生两份互相漂移的结果。

import { useMemo, useState } from "react";

import { useEditorStoreContext } from "@/components/editor/editor-context";
import { parseSrt, serializeSrtEntries } from "@/lib/timeline/srt-parser";
import { getSubtitleTracks } from "@/lib/timeline/timeline-tracks";
import { formatTimelineTime } from "@/lib/timeline/timeline-view";
import type { SrtEntry, TimelineClip } from "@/types/timeline";

const DEFAULT_SRT_NODE_ID = "srt-import";

export function EditorSubtitleTools() {
    const { project, dispatch } = useEditorStoreContext();
    const [srtText, setSrtText] = useState("");
    const [message, setMessage] = useState<string | null>(null);

    const subtitleClips = useMemo(
        () => (project?.clips ?? []).filter((c) => c.kind === "subtitle").sort((a, b) => a.startMs - b.startMs),
        [project],
    );
    const subtitleTracks = useMemo(() => (project ? getSubtitleTracks(project.tracks) : []), [project]);

    // SRT 导入：解析文本 → rebuildSubtitleClips 以 DEFAULT_SRT_NODE_ID 为权威节点重建
    // 字幕快照。确定性 id（nodeId:subtitle:index）保证重复导入原地替换，不堆积漂移。
    const importSrt = () => {
        const entries = parseSrt(srtText);
        if (entries.length === 0) {
            setMessage("未解析到有效 SRT 条目");
            return;
        }
        dispatch({
            op: "rebuildSubtitleClips",
            payload: { nodeId: DEFAULT_SRT_NODE_ID, entries, trackId: subtitleTracks[0]?.id },
        });
        setMessage(`已从节点 ${DEFAULT_SRT_NODE_ID} 重建 ${entries.length} 条字幕快照`);
    };

    // SRT 导出：当前时间线字幕快照 → 序列化 → 下载 .srt（往返一致）。
    const exportSrt = () => {
        if (subtitleClips.length === 0) {
            setMessage("时间线上没有字幕片段");
            return;
        }
        const entries: SrtEntry[] = subtitleClips.map((clip, idx) => ({
            index: clip.subtitleEntryIndex ?? idx + 1,
            startMs: clip.startMs,
            endMs: clip.startMs + clip.durationMs,
            text: clip.text ?? "",
        }));
        const content = serializeSrtEntries(entries);
        const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = "subtitles.srt";
        a.click();
        URL.revokeObjectURL(url);
        setMessage(`已导出 ${entries.length} 条字幕`);
    };

    return (
        <div className="flex h-full flex-col bg-[var(--director-sequencer-surface)]">
            <div className="director-scroll min-h-0 flex-1 overflow-y-auto p-3">
                <div className="mb-3 rounded-md border border-[var(--director-sequencer-border)] bg-[var(--director-control-hover)] p-2.5">
                    <div className="flex items-center justify-between">
                        <span className="text-xs font-medium text-[var(--director-dock-fg-strong)]">时间线字幕</span>
                        <span className="text-xs text-[var(--user-ink-muted)]">{subtitleClips.length} 条</span>
                    </div>
                    {subtitleClips.length === 0 ? (
                        <p className="mt-2 text-xs leading-relaxed text-[var(--user-ink-muted)]">暂无字幕快照。粘贴 SRT 导入后，字幕会重建到时间线。</p>
                    ) : (
                        <ul className="mt-2 space-y-1">
                            {subtitleClips.map((clip) => (
                                <SubtitleRow key={`${clip.id}:${clip.startMs}:${clip.durationMs}:${clip.text}`} clip={clip} />
                            ))}

                        </ul>
                    )}
                </div>

                <label className="mb-3 block">
                    <span>导入 SRT 文件</span>
                    <input type="file" accept=".srt,text/plain,application/x-subrip" onChange={event => { const file = event.target.files?.[0]; if (file) void file.text().then(setSrtText).catch(() => setMessage("字幕文件读取失败")); }} />
                </label>
                <label className="mb-3 block">
                    <span className="mb-1 block text-xs text-[var(--director-dock-fg)]/70">SRT 文本（导入）</span>
                    <textarea
                        value={srtText}
                        onChange={(e) => setSrtText(e.target.value)}
                        rows={8}
                        placeholder={"1\n00:00:00,500 --> 00:00:02,500\n你好，BeefTV"}
                        className="w-full resize-y rounded-md border border-[var(--director-sequencer-border)] bg-[var(--director-control-hover)] px-2 py-1.5 font-mono text-xs leading-relaxed text-[var(--director-dock-fg-strong)] outline-none focus:border-[var(--workspace-accent)]/60"
                    />
                </label>

                <div className="mb-3 flex gap-2">
                    <button
                        type="button"
                        onClick={importSrt}
                        disabled={!srtText.trim()}
                        className="flex-1 rounded-md bg-[var(--director-accent)] px-2 py-1.5 text-xs font-medium text-[var(--director-on-accent)] hover:bg-[var(--director-accent-hover)] disabled:opacity-40"
                    >
                        导入（重建字幕）
                    </button>
                    <button
                        type="button"
                        onClick={exportSrt}
                        disabled={subtitleClips.length === 0}
                        className="flex-1 rounded-md border border-[var(--director-sequencer-border)] px-2 py-1.5 text-xs text-[var(--director-dock-fg)] hover:bg-[var(--director-control-hover)] disabled:opacity-40"
                    >
                        导出 SRT
                    </button>
                </div>

                {message && <p className="mt-2 text-xs text-[var(--director-dock-fg)]/70">{message}</p>}
            </div>
        </div>
    );
}


function SubtitleRow({ clip }: { clip: TimelineClip }) {
    const { dispatch } = useEditorStoreContext();
    const [text, setText] = useState(clip.text || "");
    const [start, setStart] = useState(clip.startMs);
    const [end, setEnd] = useState(clip.startMs + clip.durationMs);
    const [error, setError] = useState("");
    const save = () => {
        if (!Number.isFinite(start) || !Number.isFinite(end) || start < 0 || end <= start) { setError("结束时间必须晚于开始时间"); return; }
        dispatch({ op: "trimClip", payload: { id: clip.id, startMs: start, durationMs: end - start } });
        dispatch({ op: "setClipProperty", payload: { id: clip.id, patch: { text } } });
        setError("");
    };
    return <li className="flex flex-col gap-2 rounded border border-[var(--director-sequencer-border)] p-2 text-xs">
        <span>{formatTimelineTime(clip.startMs)} – {formatTimelineTime(clip.startMs + clip.durationMs)}</span>
        <label>开始时间（毫秒）<input type="number" min={0} value={start} onChange={event => setStart(Number(event.target.value))} /></label>
        <label>结束时间（毫秒）<input type="number" min={0} value={end} onChange={event => setEnd(Number(event.target.value))} /></label>
        <textarea aria-label="字幕文本" value={text} onChange={event => setText(event.target.value)} />
        <button type="button" onClick={save}>保存字幕修改</button>
        {error && <span role="alert">{error}</span>}
    </li>;
}
