import { http } from "./request";
import type { GenerationTask } from "./task-center";

export type AssetSelection = {
    mode: "ids" | "filter";
    ids?: string[];
    filter?: { category?: string; folderId?: string; query?: string };
    excludedIds?: string[];
};

export type AssetConfirmationReceipt = {
    results: Array<{ candidateId: string; status: "confirmed" | "already_confirmed" | "failed"; assetId?: string; error?: string; reason?: string }>;
    confirmedCount: number;
    alreadyConfirmedCount: number;
    failedCount: number;
};

export type AssetGenerationItem = {
    id: string;
    assetId: string;
    assetTitle: string;
    category: string;
    sourceAssetVersionId: string;
    assetOperation: "character_turnaround" | "scene_image" | "prop_image";
    operationId: string;
    state: "pending" | "admitting" | "admitted" | "skipped" | "failed" | "cancelled";
    reason?: string;
    message?: string;
    taskId?: string;
    quote?: { unitCredits: number; units: number; totalCredits: number; priceVersion: number; expiresAt: string };
    task?: GenerationTask;
    delivery?: { versionId: string; adopted: boolean };
};

export type AssetGenerationBatch = {
    id: string;
    projectId: string;
    operationId: string;
    state: "awaiting_confirmation" | "running" | "paused" | "completed" | "cancelled";
    reason?: string;
    message?: string;
    revision: number;
    totalCredits: number;
    remainingCredits: number;
    createdAt: string;
    updatedAt: string;
    items: AssetGenerationItem[];
};

const batchesPath = (projectId: string) => `/projects/${encodeURIComponent(projectId)}/asset-generation-batches`;
const batchPath = (projectId: string, batchId: string) => `${batchesPath(projectId)}/${encodeURIComponent(batchId)}`;

export function confirmProjectAssetCandidates(projectId: string, selection: AssetSelection) {
    return http.post<AssetConfirmationReceipt>(`/projects/${encodeURIComponent(projectId)}/asset-candidates/confirm-batch`, { selection });
}

export function resolveProjectAssetCandidates(projectId: string, selection: AssetSelection) {
    return http.post<{ ids: string[] }>(`/projects/${encodeURIComponent(projectId)}/asset-candidates/selection`, { selection });
}

export function prepareAssetGenerationBatch(projectId: string, input: { operationId: string; selection: AssetSelection; model: string; logicalModelId?: string; config: Record<string, unknown>; regenerateExisting: boolean; capabilityOptions?: Record<string, unknown> }) {
    return http.post<AssetGenerationBatch>(batchesPath(projectId), input);
}

export function listAssetGenerationBatches(projectId: string, page = 1, pageSize = 10) {
    return http.get<{ items: AssetGenerationBatch[]; total: number; page: number; pageSize: number; activeAssetIds: string[] }>(batchesPath(projectId), { params: { page, pageSize } });
}

export function getAssetGenerationBatch(projectId: string, batchId: string) {
    return http.get<AssetGenerationBatch>(batchPath(projectId, batchId));
}

export function confirmAssetGenerationBatch(projectId: string, batchId: string, revision: number) {
    return http.post<AssetGenerationBatch>(`${batchPath(projectId, batchId)}/confirm`, { revision });
}

export function requoteAssetGenerationBatch(projectId: string, batchId: string) {
    return http.post<AssetGenerationBatch>(`${batchPath(projectId, batchId)}/requote`, {});
}

export function cancelAssetGenerationBatch(projectId: string, batchId: string) {
    return http.post<AssetGenerationBatch>(`${batchPath(projectId, batchId)}/cancel`, {});
}
