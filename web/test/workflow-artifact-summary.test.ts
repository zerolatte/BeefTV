import { afterEach, expect, test } from "bun:test";
import { artifactMediaSummary } from "@/pages/projects/detail/workflow-artifact-summary";
import { reorderProductionShots } from "@/services/api/project-production";
import { apiClient } from "@/services/api/request";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => { apiClient.defaults.adapter = originalAdapter; });

test("产物规格来自真实资源；缺失时不伪造时长和分辨率", () => {
    expect(artifactMediaSummary({ durationMs: 20000, width: 1920, height: 1080 })).toBe("20s · 1920 × 1080");
    expect(artifactMediaSummary({ width: 1024, height: 1024 })).toBe("1024 × 1024");
    expect(artifactMediaSummary({ durationMs: 0, width: 0, height: 0 })).toBe("");
    expect(artifactMediaSummary()).toBe("");
});

test("镜头上移下移请求完整集顺序及预期项目修订", async () => {
    let actual: unknown;
    apiClient.defaults.adapter = async config => {
        actual = { method: config.method, url: config.url, body: JSON.parse(String(config.data)) };
        return { status: 200, statusText: "OK", headers: {}, config, data: { code: 0, data: { shotIds: ["shot-2", "shot-1"], revision: 13 } } };
    };
    expect(await reorderProductionShots("project/a", "unit b", ["shot-2", "shot-1"], 12)).toEqual({ shotIds: ["shot-2", "shot-1"], revision: 13 });
    expect(actual).toEqual({ method: "patch", url: "/projects/project%2Fa/units/unit%20b/shots/reorder", body: { shotIds: ["shot-2", "shot-1"], expectedRevision: 12 } });
});
