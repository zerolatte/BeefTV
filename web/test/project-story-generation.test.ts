import { describe, expect, test } from "bun:test";
import { createUniqueProjectName } from "@/pages/projects/project-story-generation";
import { ApiError } from "@/services/api/request";
import type { createProject, Project } from "@/services/api/projects";

describe("AI 章节生成的项目创建", () => {
    test("依据重名原因递增名称，并完整保留故事请求", async () => {
        const requests: Parameters<typeof createProject>[0][] = [];
        const create: typeof createProject = async input => {
            requests.push(input);
            if (requests.length < 3) throw new ApiError("对外文案可变化", { status: 409, code: 409, reason: "project_name_conflict" });
            return { project: { id: "new-project", name: input.name } as Project };
        };
        const result = await createUniqueProjectName("  午夜便利店的故事  ", null, create);
        expect(requests.map(input => input.name)).toEqual(["午夜便利店的故事", "午夜便利店的故事（2）", "午夜便利店的故事（3）"]);
        expect(requests[2]).toMatchObject({ description: "午夜便利店的故事", aspectRatio: "9:16", type: "short-drama", sourceType: "blank" });
        expect(result.project.id).toBe("new-project");
    });

    test("系统错误、网络错误及其他冲突均不能重复创建", async () => {
        for (const failure of [new ApiError("UNIQUE projects.user_id projects.name", { status: 500, reason: "internal" }), new ApiError("冲突", { status: 409, reason: "stale_revision" }), new Error("网络断开")]) {
            let calls = 0;
            await expect(createUniqueProjectName("故事", null, async () => { calls++; throw failure; })).rejects.toBe(failure);
            expect(calls).toBe(1);
        }
    });

    test("持续重名有限重试且不会截断扩展字符", async () => {
        const names: string[] = [];
        const failure = new ApiError("名称已存在", { status: 409, reason: "project_name_conflict" });
        await expect(createUniqueProjectName("🎬".repeat(25), null, async input => { names.push(input.name); throw failure; })).rejects.toBe(failure);
        expect(names.length).toBe(6);
        expect(names[0]).toBe("🎬".repeat(24));
        expect(names[5]).toBe("🎬".repeat(24) + "（6）");
    });
});
