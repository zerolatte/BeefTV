import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ArtifactStatus } from "@/pages/projects/detail/workflow-shared";
import { deliveryPendingTaskOutcome, readyTaskOutcome } from "@/lib/task-outcome";
import type { GenerationTask } from "@/services/api/task-center";
import type { ShotArtifact } from "@/services/api/projects";

test("最新任务可取回时，旧定稿和failed状态不掩盖任务结果", () => {
    const task = { id: "task", status: "failed", outcome: deliveryPendingTaskOutcome() } as GenerationTask;
    const artifact = { id: "old", selected: true, status: "ready" } as ShotArtifact;
    const html = renderToStaticMarkup(<ArtifactStatus task={task} artifact={artifact} />);
    expect(html).toContain("正在取回结果");
    expect(html).not.toContain("生成失败");
    expect(html).not.toContain("已定稿");
});

test("任务结果已就绪却未登记产物时明确显示待同步", () => {
    const task = { id: "task", status: "succeeded", outcome: readyTaskOutcome() } as GenerationTask;
    expect(renderToStaticMarkup(<ArtifactStatus task={task} />)).toContain("待同步结果");
    expect(renderToStaticMarkup(<ArtifactStatus task={{ ...task, outcome: undefined }} />)).toContain("等待任务状态");
});
