import { describe, expect, test } from "bun:test";
import { createProjectStorySession, projectStoryAction, type ProjectStoryInput } from "@/pages/projects/project-story-session";
import { deliveryPendingTaskOutcome, notChargedTaskOutcome, readyTaskOutcome, runningTaskOutcome } from "@/lib/task-outcome";
import { GenerationSubmissionUnknownError } from "@/services/api/generation-submission";
import { ApiError } from "@/services/api/request";
import type { GenerationTask } from "@/services/api/task-center";
import type { Project, ProjectUnit } from "@/services/api/projects";

type Ports = NonNullable<Parameters<typeof createProjectStorySession>[2]>;
const input: ProjectStoryInput = { story: "便利店收到未来的信", style: null, chapterCount: "2", structure: "单线推进", wordCount: "500", perspective: "第三人称", tone: "悬疑", characterScale: "2 个", chapterLength: "短", config: { model: "model", textModel: "model" } as ProjectStoryInput["config"] };
const answer = JSON.stringify({ title: "未来来信", chapters: [{ title: "第一章", content: "收到信" }, { title: "第二章", content: "找到寄信人" }] });
const task = (outcome = readyTaskOutcome()): GenerationTask => ({ id: "task-1", projectId: "project-1", type: "canvas_text", status: "succeeded", outcome, resultJson: JSON.stringify({ text: answer }) } as GenerationTask);

function fixture(overrides: Partial<Ports> = {}) {
    const counts = { create: 0, generate: 0, find: 0, query: 0, recover: 0, wait: 0, imported: 0 };
    const calls: Parameters<Ports["generate"]>[0][] = [];
    let ids = 0;
    const ports: Ports = {
        createProject: async () => { counts.create++; return { project: { id: "project-1" } as Project }; },
        generate: async options => { counts.generate++; calls.push(options); options.onTaskUpdate?.(task()); return { text: answer }; },
        findTask: async () => { counts.find++; return task(); },
        queryTask: async () => { counts.query++; return task(); },
        recoverTask: async () => { counts.recover++; return task(); },
        waitTask: async () => { counts.wait++; return task(); },
        importUnits: async (_projectId, units) => { counts.imported++; expect(units).toHaveLength(2); return { units: units as ProjectUnit[] }; },
        createId: () => `operation-${++ids}`,
        ...overrides,
    };
    const session = createProjectStorySession(input, () => {}, ports);
    return { session, counts, calls, ports };
}

describe("项目入口章节生成恢复", () => {
    test("生成两章且重复点击共享正在执行的尝试", async () => {
        const { session, counts, calls } = fixture();
        const first = session.run();
        expect(session.run()).toBe(first);
        expect(await first).toBe("project-1");
        expect(counts.create).toBe(1);
        expect(counts.generate).toBe(1);
        expect(counts.imported).toBe(1);
        expect(calls[0].metadata?.promptTemplateVariables).toMatchObject({ 章节数量: "2" });
        expect(await session.run()).toBe("project-1");
        expect(counts.imported).toBe(1);
    });

    test("失败保留项目和输出，重新生成只复用项目并换新操作标识", async () => {
        let generationCount = 0;
        const failed = task(notChargedTaskOutcome());
        const calls: Parameters<Ports["generate"]>[0][] = [];
        const { session, counts } = fixture({
            generate: async options => {
                calls.push(options);
                if (++generationCount === 1) { options.onTextDelta?.("已输出的草稿"); options.onTaskUpdate?.(failed); throw new Error("模型返回明确失败"); }
                options.onTaskUpdate?.(task());
                return { text: answer };
            },
            queryTask: async () => failed,
        });
        expect(await session.run()).toBeUndefined();
        expect(session.snapshot()).toMatchObject({ projectId: "project-1", preview: "已输出的草稿", error: "模型返回明确失败", busy: false });
        expect(projectStoryAction(session.snapshot())?.kind).toBe("regenerate");
        expect(await session.run("regenerate")).toBe("project-1");
        expect(counts.create).toBe(1);
        expect(calls[1].projectId).toBe("project-1");
        expect(calls[1].retryOf).toBe("task-1");
        expect(calls[1].clientOperationId).not.toBe(calls[0].clientOperationId);
    });

    test("已受理任务中断后继续观察，不创建新项目或任务", async () => {
        const { session, counts } = fixture({ generate: async options => { options.onTaskUpdate?.(task(runningTaskOutcome())); throw new Error("网络断开"); }, queryTask: async () => task(runningTaskOutcome()) });
        await session.run();
        expect(projectStoryAction(session.snapshot())?.kind).toBe("query");
        expect(await session.run("query")).toBe("project-1");
        expect(counts.create).toBe(1);
        expect(counts.wait).toBe(1);
        expect(counts.imported).toBe(1);
    });

    test("重新生成准入拒绝后继续提交保留同一身份和重试关系", async () => {
        const calls: Parameters<Ports["generate"]>[0][] = [];
        const { session, counts } = fixture({ generate: async options => {
            calls.push(options);
            if (calls.length === 1) { options.onTaskUpdate?.(task(notChargedTaskOutcome())); throw new Error("明确失败"); }
            if (calls.length === 2) throw new ApiError("余额不足", { status: 402 });
            options.onTaskUpdate?.(task()); return { text: answer };
        }, queryTask: async () => task(notChargedTaskOutcome()) });
        await session.run();
        await session.run("regenerate");
        await session.run("submit");
        expect(counts.create).toBe(1);
        expect(calls[2].clientOperationId).toBe(calls[1].clientOperationId);
        expect(calls[2].retryOf).toBe(calls[1].retryOf);
        expect(calls[2].attemptGroupId).toBe(calls[1].attemptGroupId);
    });

    test("可取回结果使用原任务恢复入口，不重新生成", async () => {
        const { session, counts } = fixture({ generate: async options => { options.onTaskUpdate?.(task(deliveryPendingTaskOutcome())); throw new Error("结果保存失败"); }, queryTask: async () => task(deliveryPendingTaskOutcome()) });
        await session.run();
        expect(projectStoryAction(session.snapshot())?.label).toBe("继续取回原结果");
        expect(await session.run("query")).toBe("project-1");
        expect(counts.recover).toBe(1);
        expect(counts.create).toBe(1);
    });

    test("提交回执不确定时只查询，查不到也不能重提", async () => {
        let generates = 0;
        const { session, counts } = fixture({ generate: async options => { generates++; throw new GenerationSubmissionUnknownError(options.clientOperationId!, new Error("超时")); }, findTask: async () => undefined });
        await session.run();
        expect(projectStoryAction(session.snapshot())?.label).toBe("查询原任务回执");
        await session.run("query");
        await session.run("submit");
        expect(counts.create).toBe(1);
        expect(generates).toBe(1);
        expect(session.snapshot().error).toContain("尚未查到原任务回执");
    });

    test("提交准入明确拒绝后可继续提交，但不再创建项目", async () => {
        let generates = 0;
        const { session, counts } = fixture({ generate: async options => {
            if (++generates === 1) throw new ApiError("余额不足", { status: 402, reason: "insufficient_credits" });
            options.onTaskUpdate?.(task()); return { text: answer };
        } });
        await session.run();
        expect(projectStoryAction(session.snapshot())?.kind).toBe("submit");
        await session.run();
        expect(counts.create).toBe(1);
        expect(generates).toBe(2);
    });

    test("重新生成前重新读取outcome，新的运行状态阻止付费提交", async () => {
        let generates = 0;
        const { session } = fixture({ generate: async options => { generates++; options.onTaskUpdate?.(task(notChargedTaskOutcome())); throw new Error("失败"); }, queryTask: async () => task(runningTaskOutcome()) });
        await session.run();
        await session.run("regenerate");
        expect(generates).toBe(1);
        expect(session.snapshot().error).toContain("状态已变化");
        expect(projectStoryAction(session.snapshot())?.kind).toBe("query");
    });

    test("导入回执丢失保留完整结果，不重复导入和生成", async () => {
        let imports = 0;
        const { session, counts } = fixture({ importUnits: async () => { imports++; throw new Error("连接中断"); } });
        await session.run();
        expect(session.snapshot().preview).toBe(answer);
        expect(session.snapshot().error).toContain("不会重复导入");
        expect(projectStoryAction(session.snapshot())).toBeUndefined();
        await session.run("query");
        expect(imports).toBe(1);
        expect(counts.generate).toBe(1);
    });

    test("章节数量不匹配时保留原草稿且不导入", async () => {
        const text = JSON.stringify({ chapters: [{ title: "唯一章", content: "正文" }] });
        const { session, counts } = fixture({ generate: async options => { options.onTaskUpdate?.(task()); return { text }; } });
        await session.run();
        expect(counts.imported).toBe(0);
        expect(session.snapshot().error).toContain("与选择的 2 章不一致");
        expect(session.snapshot().preview).toBe(text);
    });

    test("项目创建响应不明时禁止再次创建", async () => {
        let creates = 0;
        const { session } = fixture({ createProject: async () => { creates++; throw new Error("连接中断"); } });
        await session.run();
        expect(projectStoryAction(session.snapshot())).toBeUndefined();
        await session.run();
        expect(creates).toBe(1);
        expect(session.snapshot().error).toContain("核对项目列表");
    });
});
