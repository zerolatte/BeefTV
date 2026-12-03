import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { deliveryPendingTaskOutcome, readyTaskOutcome, runningTaskOutcome } from "@/lib/task-outcome";
import { ProductionBatchReceipt } from "@/pages/projects/detail/production-batch-receipt";
import type { ProductionBatch } from "@/services/api/project-production";
import type { ProjectDetail } from "@/services/api/projects";
import type { GenerationTask } from "@/services/api/task-center";

const item: ProductionBatch["items"][number] = { id: "receipt", shotId: "shot", shotRevisionId: "revision", operationId: "operation", taskId: "accepted-task" };
function render(task?: Partial<GenerationTask>, receipt = item) {
    const detail = { shots: [{ id: "shot", title: "雨夜镜头" }], tasks: task ? [{ id: "accepted-task", ...task }] : [] } as unknown as ProjectDetail;
    return renderToStaticMarkup(<ProductionBatchReceipt item={receipt} kind="image" detail={detail} onOpenShot={() => {}} />);
}

test("已受理项完整展示镜头与任务标识，并以outcome显示生成中", () => {
    const html = render({ status: "failed", outcome: runningTaskOutcome() });
    expect(html).toContain("雨夜镜头");
    expect(html).toContain("accepted-task");
    expect(html).toContain("任务标识");
    expect(html).not.toContain("打开镜头重新生成");
    expect(html).toContain("查看镜头");
});

test("可取回原任务项指向继续取回，不按失败status展示重生成", () => {
    const html = render({ status: "failed", outcome: deliveryPendingTaskOutcome() });
    expect(html).toContain("打开镜头继续取回");
    expect(html).not.toContain("打开镜头重新生成");
});

test("完成项查看产物，缺失outcome项不提供恢复或重生成", () => {
    expect(render({ outcome: readyTaskOutcome() })).toContain("查看产物");
    const html = render({ status: "completed" });
    expect(html).toContain("等待任务状态");
    expect(html).not.toContain("查看产物");
    expect(html).not.toContain("打开镜头继续取回");
    expect(html).not.toContain("打开镜头重新生成");
});

test("未受理项保留具体拒绝原因，已受理但尚无任务详情项继续等待", () => {
    const rejected = render(undefined, { ...item, taskId: undefined, error: "固定资产版本不匹配" });
    expect(rejected).toContain("未受理");
    expect(rejected).toContain("固定资产版本不匹配");
    expect(rejected).not.toContain("任务标识");
    expect(render()).toContain("等待任务状态");
    expect(render()).toContain("accepted-task");
});
