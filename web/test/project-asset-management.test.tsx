import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { deliveryPendingTaskOutcome, readyTaskOutcome, runningTaskOutcome, taskOutcomeCopy } from "@/lib/task-outcome";
import { assetDefinitionFields, updateAssetDefinition } from "@/pages/projects/detail/project-asset-definition";
import { assetGenerationCategory, assetSelectionCount, emptyAssetSelection, freezeAssetSelection, isAssetSelected, setAssetSelectionItems } from "@/pages/projects/detail/project-asset-selection";
import { ProjectAssetSelectionBar } from "@/pages/projects/detail/project-asset-selection-bar";
import { assetBatchHasActiveTasks, ProjectAssetGenerationReceipt } from "@/pages/projects/detail/project-asset-generation-receipt";
import type { AssetGenerationBatch, AssetGenerationItem, AssetSelection } from "@/services/api/project-asset-generation";
import type { GenerationTask } from "@/services/api/task-center";
import { splitGenerationProviderConfig } from "@/services/api/generation-provider-config";

const receiptItem: AssetGenerationItem = { id: "item", assetId: "asset", assetTitle: "旧信封", category: "prop", sourceAssetVersionId: "source-version", assetOperation: "prop_image", operationId: "operation", state: "admitted", taskId: "accepted-task" };
const receipt = (item: AssetGenerationItem): AssetGenerationBatch => ({ id: "batch", projectId: "project", operationId: "batch-operation", state: "completed", revision: 1, totalCredits: 12, remainingCredits: 0, createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z", items: [item] });
const task = (value: Partial<GenerationTask>) => ({ id: "accepted-task", ...value } as GenerationTask);
const renderReceipt = (item: AssetGenerationItem) => renderToStaticMarkup(<ProjectAssetGenerationReceipt batch={receipt(item)} onRecover={() => {}} onOpenAsset={() => {}} />);

describe("项目资产跨页选择", () => {
    test("全部筛选确认先冻结名单，失败重试不重新包含新出现候选", async () => {
        let resolves = 0;
        const resolver = async () => { resolves += 1; return { ids: resolves === 1 ? ["a", "b", "a"] : ["a", "b", "new"] }; };
        const frozen = await freezeAssetSelection({ mode: "filter", filter: { category: "prop" } }, resolver);
        const retry = await freezeAssetSelection(frozen, resolver);
        expect(frozen).toEqual({ mode: "ids", ids: ["a", "b"] });
        expect(retry).toEqual(frozen);
        expect(resolves).toBe(1);
    });
    test("翻页添加选择保留前页，取消本页不影响其它页", () => {
        let selection = setAssetSelectionItems(emptyAssetSelection(), ["a", "b"], true);
        selection = setAssetSelectionItems(selection, ["c"], true);
        expect(assetSelectionCount(selection, 50)).toBe(3);
        selection = setAssetSelectionItems(selection, ["a", "b"], false);
        expect(selection.ids).toEqual(["c"]);
        expect(isAssetSelected(selection, "c")).toBe(true);
    });

    test("选择全部筛选结果后排除项可跨页恢复，保留根目录空串", () => {
        const all: AssetSelection = { mode: "filter", filter: { category: "environment", folderId: "", query: "雨夜" }, excludedIds: [] };
        const excluded = setAssetSelectionItems(all, ["a", "b"], false);
        expect(assetSelectionCount(excluded, 48)).toBe(46);
        expect(isAssetSelected(excluded, "a")).toBe(false);
        expect(isAssetSelected(excluded, "z")).toBe(true);
        const restored = setAssetSelectionItems(excluded, ["b"], true);
        expect(restored.excludedIds).toEqual(["a"]);
        expect(restored.filter?.folderId).toBe("");
        expect(all.excludedIds).toEqual([]);
    });

    test("候选选择与已确认选择相互独立且仅三类可生成", () => {
        const candidateSelection = setAssetSelectionItems(emptyAssetSelection(), ["candidate"], true);
        const assetSelection = setAssetSelectionItems(emptyAssetSelection(), ["asset"], true);
        expect(isAssetSelected(candidateSelection, "asset")).toBe(false);
        expect(isAssetSelected(assetSelection, "candidate")).toBe(false);
        expect(["character", "environment", "prop", "image", "audio", "video"].filter(assetGenerationCategory)).toEqual(["character", "environment", "prop"]);
    });

    test("仅选满本页后显式提供全部筛选结果入口", () => {
        const render = (selection: AssetSelection) => renderToStaticMarkup(<ProjectAssetSelectionBar label="候选" selection={selection} onChange={() => {}} pageIds={["a", "b"]} total={48} filter={{ category: "prop" }} />);
        expect(render({ mode: "ids", ids: ["a"] })).not.toContain("选择全部筛选结果");
        expect(render({ mode: "ids", ids: ["a", "b"] })).toContain("选择全部筛选结果（48）");
        expect(render({ mode: "filter", filter: { category: "prop" }, excludedIds: ["b"] })).toContain("已选 47 项（跨页）");
    });
});

describe("资产生成后台回执", () => {
    test("批次持久化配置复用平台渠道剥离规则，不保存凭据与内部地址", () => {
        const source = { model: "image-model", channelId: "channel", quality: "high", baseUrl: "https://provider.invalid", apiKey: "private-key", headers: [{ name: "Authorization", value: "private-value" }], credentialRef: "private-ref", referenceAssetOrigin: "https://asset.invalid" };
        const result = splitGenerationProviderConfig(source);
        expect(result.provider).toEqual({ model: "image-model", channelId: "channel", quality: "high" });
        expect(result.credentials.apiKey).toBe("private-key");
        expect(source.apiKey).toBe("private-key");
    });
    test("根据outcome展示运行与取回，不被失败status误导", () => {
        const running = { ...receiptItem, task: task({ status: "failed", outcome: runningTaskOutcome() }) };
        expect(renderReceipt(running)).toContain("生成中");
        expect(renderReceipt(running)).not.toContain("继续取回原任务");
        expect(assetBatchHasActiveTasks(receipt(running))).toBe(true);
        const retrievable = { ...receiptItem, task: task({ status: "failed", outcome: deliveryPendingTaskOutcome() }) };
        expect(renderReceipt(retrievable)).toContain("继续取回原任务");
        expect(renderReceipt(retrievable)).not.toContain("重新生成");
    });

    test("迟到成功版本不宣称已采用，提供版本入口", () => {
        const item = { ...receiptItem, task: task({ outcome: readyTaskOutcome() }), delivery: { versionId: "new-version", adopted: false } };
        expect(renderReceipt(item)).toContain("新版本待采用");
        expect(renderReceipt(item)).toContain("查看资产版本");
        expect(assetBatchHasActiveTasks(receipt(item))).toBe(false);
    });

    test("跳过和受理失败保留具体原因，无task时不出现取回入口", () => {
        const item = { ...receiptItem, taskId: undefined, state: "skipped" as const, message: "已有设定图，已按补缺图策略跳过" };
        expect(renderReceipt(item)).toContain("已有设定图");
        expect(renderReceipt(item)).not.toContain("继续取回原任务");
        expect(renderReceipt({ ...item, state: "failed", message: "资产版本已更新，请重新预览报价" })).toContain("资产版本已更新");
    });

    test("批次受理结束但原任务仍在运行时继续轮询", () => {
        expect(assetBatchHasActiveTasks(receipt(receiptItem))).toBe(true);
        expect(assetBatchHasActiveTasks({ ...receipt({ ...receiptItem, taskId: undefined, state: "pending" }), state: "awaiting_confirmation" })).toBe(false);
        expect(taskOutcomeCopy({ ...deliveryPendingTaskOutcome(), reason: "asset_binding_pending" }).message).toContain("正在登记新版本");
    });
});

describe("场景和道具结构化设定", () => {
    test("展示所有现存文字和文字列表，嵌套字段可编辑且只保留一处prompt", () => {
        const definition = { appearance: "泛黄纸质信封", materials: ["纸", "火漆"], environment: { lighting: "清晨侧光" }, visible: true, prompt: "旧提示词" };
        const fields = assetDefinitionFields(definition);
        expect(fields.map((field) => field.label)).toContain("外观特征");
        expect(fields.find((field) => field.path.join(".") === "environment.lighting")?.value).toBe("清晨侧光");
        const values = Object.fromEntries(fields.map((field, index) => [String(index), field.path[0] === "materials" ? "牛皮纸\n金色火漆" : field.value]));
        const updated = updateAssetDefinition(definition, fields, values);
        expect(updated.materials).toEqual(["牛皮纸", "金色火漆"]);
        expect(updated.visible).toBe(true);
        expect(updated.environment).toEqual({ lighting: "清晨侧光" });
        expect(updated).not.toHaveProperty("prompt");
        expect(definition.prompt).toBe("旧提示词");
    });
});
