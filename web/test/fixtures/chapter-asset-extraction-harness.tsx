import { useState } from "react";
import { createRoot } from "react-dom/client";
import { ChapterAssetExtractionStatus } from "@/pages/projects/detail/chapter-asset-extraction";
import { notChargedTaskOutcome, readyTaskOutcome } from "@/lib/task-outcome";
import type { GenerationTask } from "@/services/api/task-center";

const failed: GenerationTask = { id: "test-task", type: "canvas_text", status: "failed", prompt: "", attempts: 1, createdAt: "2026-12-04T06:00:00Z", updatedAt: "2026-12-04T06:00:02Z", outcome: notChargedTaskOutcome(), error: "模型服务暂时不可用，请稍后再试。" };

function Harness() {
    const [mode, setMode] = useState("failed");
    const [calls, setCalls] = useState({ retry: 0, refresh: 0, view: 0 });
    const record = (kind: keyof typeof calls) => setCalls(current => ({ ...current, [kind]: current[kind] + 1 }));
    const task = mode === "ready" || mode === "applied" ? { ...failed, status: "succeeded" as const, outcome: readyTaskOutcome(), error: undefined } : failed;
    return <main>
        <h1>章节资产提取反馈组件回归</h1>
        <nav>{[["failed", "模拟后端失败"], ["busy", "模拟正在提取"], ["ready", "模拟结果待写入"], ["applied", "模拟结果已写入"]].map(([value, label]) => <button key={value} onClick={() => setMode(value)}>{label}</button>)}</nav>
        <ChapterAssetExtractionStatus task={task} busy={mode === "busy"} applied={mode === "applied"} onRetry={() => { record("retry"); setMode("busy"); }} onRefresh={() => record("refresh")} onViewAssets={() => record("view")} />
        <output aria-label="回调计数">{JSON.stringify(calls)}</output>
    </main>;
}

createRoot(document.getElementById("root")!).render(<Harness />);
