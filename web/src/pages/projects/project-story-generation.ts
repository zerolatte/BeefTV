import type { CanvasStylePreset } from "@/lib/canvas/canvas-style-catalog";
import { createStyleProfileSnapshot, serializeStyleProfile } from "@/lib/canvas/style-profile";
import { createProject } from "@/services/api/projects";
import { ApiError } from "@/services/api/request";

// 只在服务端明确报告重名时尝试新名称；网络或服务故障不能触发重复创建。
export async function createUniqueProjectName(story: string, selectedStyle: CanvasStylePreset | null, create = createProject) {
    const description = story.trim();
    const base = Array.from(description).slice(0, 24).join("");
    const input = {
        type: "short-drama",
        aspectRatio: "9:16",
        sourceType: "blank",
        description,
        ...(selectedStyle ? { stylePresetId: selectedStyle.id, styleProfileJson: serializeStyleProfile(selectedStyle.profile || createStyleProfileSnapshot(selectedStyle)) } : {}),
    };
    for (let attempt = 0; ; attempt += 1) {
        try {
            return await create({ ...input, name: attempt === 0 ? base : `${base}（${attempt + 1}）` });
        } catch (error) {
            if (!(error instanceof ApiError) || error.reason !== "project_name_conflict" || attempt >= 5) throw error;
        }
    }
}
