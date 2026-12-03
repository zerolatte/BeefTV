import { expect, test } from "bun:test";
import { generateChapterStoryboard } from "@/pages/projects/detail/project-chapter-ai";
import { apiClient } from "@/services/api/request";
import type { GenerationTask } from "@/services/api/task-center";
import { defaultConfig } from "@/stores/use-config-store";

test("章节分镜通过现有文本任务返回待预览结果，不自动写入镜头", async () => {
    const originalAdapter = apiClient.defaults.adapter;
    const requests: { method?: string; url?: string; body?: unknown }[] = [];
    const task: GenerationTask = {
        id: "chapter-storyboard-task", projectId: "project-1", type: "canvas_text", status: "succeeded", prompt: "", attempts: 1, createdAt: "", updatedAt: "",
        resultJson: JSON.stringify({ mode: "text", text: JSON.stringify({ rows: [{ plotDescription: "雨夜来信", durationSeconds: 5, dialogue: "请进" }] }) }),
    };
    apiClient.defaults.adapter = async (config) => {
        requests.push({ method: config.method, url: config.url, ...(config.data ? { body: JSON.parse(config.data) } : {}) });
        if (config.url !== "/tasks" && config.url !== `/tasks/${task.id}`) throw new Error("不应发起额外写入");
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: task, msg: "", reason: "" } };
    };
    try {
        const result = await generateChapterStoryboard({
            projectId: "project-1", chapterId: "chapter-1", chapterTitle: "雨夜来信", sourceText: "林默推门，屋内传来请进。",
            projectStyle: { presetId: "urban-live-action", title: "都市写实", prompt: "都市写实" }, characters: [], assets: [],
            config: { ...defaultConfig, model: "test-text", textModel: "test-text" }, skills: [], selectedSkillIds: [], approvedRevision: 3, approvedShotIds: ["shot-1"],
        });
        expect(result.taskId).toBe(task.id);
        expect(result.rows).toHaveLength(1);
        expect(result.rows[0]).toMatchObject({ plotDescription: "雨夜来信", dialogue: "请进", durationSeconds: 5 });
        expect(requests.filter((request) => request.method !== "get")).toEqual([expect.objectContaining({
            method: "post", url: "/tasks", body: expect.objectContaining({
                projectId: "project-1", type: "canvas_text", operation: "storyboard", model: "test-text",
                input: expect.objectContaining({ mode: "text", metadata: expect.objectContaining({
                    domainProjectId: "project-1", chapterId: "chapter-1", source: "short-drama-chapter-storyboard", approvedRevision: 3, approvedShotIds: ["shot-1"],
                }) }),
            }),
        })]);
    } finally {
        apiClient.defaults.adapter = originalAdapter;
    }
});

test("镜头画面使用已绑定资产的 @ 引用编辑器", async () => {
    const source = await Bun.file(new URL("../src/pages/projects/detail/workflow-production-workbench.tsx", import.meta.url)).text();
    expect(source).toContain('name="plotDescription"');
    expect(source).toContain('<ShotAssetMentionTextarea variant="scene"');
    expect(source).toContain("resolveShotAssetMentionPrompt(basePrompt, shotAssetReferenceContext");
    expect(source).toContain("<Image.PreviewGroup>");
});

test("技能选择器占满表单宽度", async () => {
    const source = await Bun.file(new URL("../src/components/skills/skill-runtime-picker.tsx", import.meta.url)).text();
    expect(source).toContain('style={{ width: "100%" }}');
});

test("画布分镜生成统一经过 Skill Runtime", async () => {
    const source = await Bun.file(new URL("../src/pages/canvas/use-canvas-storyboard.ts", import.meta.url)).text();
    expect(source).toContain('profile: "shortDrama"');
    expect(source).toContain("skillRuntime.prepare");
    expect(source).toContain("...skillExecution.metadata");
    expect(source).not.toContain("getSkillFile");
    expect(source).not.toContain("getSkillBundle");
});
