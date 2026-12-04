import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ChapterAssetExtractionStatus, latestChapterAssetTask, updateChapterTaskSnapshot } from "@/pages/projects/detail/chapter-asset-extraction";
import { deliveryPendingTaskOutcome, notChargedTaskOutcome, readyTaskOutcome, resultTargetUnavailableTaskOutcome, runningTaskOutcome } from "@/lib/task-outcome";
import type { GenerationTask } from "@/services/api/task-center";
import { createChapterSubmissionLock } from "@/pages/projects/detail/chapter-submission-lock";

function task(overrides: Partial<GenerationTask> = {}): GenerationTask {
    return { id: "failed-task", projectId: "project", type: "canvas_text", status: "failed", prompt: "", attempts: 1, createdAt: "2026-12-04T06:00:00Z", updatedAt: "2026-12-04T06:00:02Z", clientContext: { chapterId: "chapter-a", chapterOperation: "characters" }, outcome: notChargedTaskOutcome(), error: "模型服务暂时不可用，请稍后再试。", ...overrides };
}

function render(current: GenerationTask | undefined, options: { busy?: boolean; applied?: boolean; disabled?: boolean } = {}) {
    return renderToStaticMarkup(<ChapterAssetExtractionStatus task={current} busy={false} applied={false} {...options} onRetry={() => {}} onRefresh={() => {}} onViewAssets={() => {}} />);
}

describe("章节资产提取反馈", () => {
    test("同章同步防重入，切换项目或章节后旧请求不能释放新提交", () => {
        const lock = createChapterSubmissionLock();
        const first = lock.acquire("project-a", "chapter-a")!;
        expect(lock.acquire("project-a", "chapter-a")).toBeNull();
        const second = lock.acquire("project-b", "chapter-a")!;
        expect(second).toEqual({ projectId: "project-b", chapterId: "chapter-a" });
        expect(lock.acquire("project-a", "chapter-a")).toBeNull();
        expect(lock.release(first)).toBe(true);
        expect(lock.release(first)).toBe(false);
        expect(lock.acquire("project-b", "chapter-a")).toBeNull();
        const third = lock.acquire("project-b", "chapter-b")!;
        expect(lock.release(second)).toBe(true);
        expect(lock.release(third)).toBe(true);
        expect(lock.acquire("project-b", "chapter-b")).not.toBeNull();
    });
    test("刷新后使用当前章节最新任务，忽略其他章节和分镜任务", () => {
        const latest = task({ id: "new-failure", createdAt: "2026-12-04T08:00:00Z" });
        const tasks = [task(), task({ id: "other-chapter", createdAt: "2026-12-04T09:00:00Z", clientContext: { chapterId: "chapter-b", chapterOperation: "characters" } }), task({ id: "storyboard", createdAt: "2026-12-04T10:00:00Z", clientContext: { chapterId: "chapter-a", chapterOperation: "storyboard" } }), latest];
        const restored = latestChapterAssetTask(JSON.parse(JSON.stringify(tasks)), "chapter-a");
        expect(restored?.id).toBe("new-failure");
        const html = render(restored);
        expect(html).toContain('role="alert"');
        expect(html).toContain("本章资产提取失败");
        expect(html).toContain(latest.error!);
        expect(html).toContain("重新提取");
        expect(html).not.toContain("new-failure");
    });

    test("开始新任务隐藏旧错误，终态快照替换同一任务且不重复", () => {
        expect(render(task(), { busy: true })).not.toContain("模型服务暂时不可用");
        const running = task({ id: "new-task", status: "running", outcome: runningTaskOutcome(), createdAt: "2026-12-04T11:00:00Z", error: undefined });
        const pending = updateChapterTaskSnapshot([task()], running);
        expect(render(latestChapterAssetTask(pending, "chapter-a"))).toContain("正在处理本次资产提取");
        const failed = task({ ...running, status: "failed", outcome: notChargedTaskOutcome(), error: "本次模型请求失败" });
        const settled = updateChapterTaskSnapshot(pending, failed);
        expect(settled).toHaveLength(2);
        expect(render(latestChapterAssetTask(settled, "chapter-a"))).toContain("本次模型请求失败");
    });

    test("可取回或禁止重试只展示查询入口，不给重新提取按钮", () => {
        const retrievable = render(task({ outcome: deliveryPendingTaskOutcome() }));
        expect(retrievable).toContain("刷新原任务状态");
        expect(retrievable).not.toContain("重新提取");
        const blocked = render(task({ outcome: resultTargetUnavailableTaskOutcome() }));
        expect(blocked).toContain("刷新任务状态");
        expect(blocked).not.toContain("重新提取");
    });

    test("成功任务尚未写入不能显示成功，确认写入后才提供结果入口", () => {
        const completed = task({ status: "succeeded", outcome: readyTaskOutcome(), error: undefined });
        expect(render(completed)).toContain("提取结果尚未写入资产");
        expect(render(completed)).toContain("重新读取结果");
        expect(render(completed)).not.toContain("查看提取结果");
        const html = render(completed, { applied: true });
        expect(html).toContain("本章资产提取已完成");
        expect(html).toContain("查看提取结果");
        expect(html).not.toContain("待确认列表");
    });

    test("未保存章节禁用重新提取，已有成功记录不能覆盖最新失败", () => {
        expect(render(task(), { disabled: true, applied: true })).toContain("disabled");
        expect(render(task(), { applied: true })).toContain("本章资产提取失败");
        expect(render(task(), { applied: true })).not.toContain("查看提取结果");
        expect(render(undefined)).toBe("");
    });
});
