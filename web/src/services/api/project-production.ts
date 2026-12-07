import { http } from "./request";
import type { TimelineProject } from "@/types/timeline";
import type { GenerationTask } from "./task-center";
import type { CharacterRepresentation, ProjectAsset } from "./projects";

export type UnitTimeline = { unitId: string; projectId: string; revision: number; timeline: TimelineProject | null; updatedAt: string };
export type ShotApproval = { shotId: string; type: string; artifactId: string; shotRevisionId: string; revision: number };
export type ProjectDelivery = { id: string; operationId: string; timelineRevision: number; taskId: string; videoResourceId: string; subtitleResourceId?: string; packageResourceId: string; createdAt: string; task?: GenerationTask };
export type ProductionBatch = { id: string; kind: "image" | "video"; items: Array<{ id: string; shotId: string; shotRevisionId: string; operationId: string; taskId?: string; error?: string }> };
const unitPath = (projectId: string, unitId: string) => `/projects/${encodeURIComponent(projectId)}/units/${encodeURIComponent(unitId)}`;

export function reorderProductionShots(projectId: string, unitId: string, shotIds: string[], expectedRevision: number) {
    return http.patch<{ shotIds: string[]; revision: number }>(`${unitPath(projectId, unitId)}/shots/reorder`, { shotIds, expectedRevision });
}

export function listProductionAssetVersions(projectId: string, assetId: string) {
    return http.get<{ asset: ProjectAsset; versions: Array<{ id: string; assetId: string; version: number; status: string; definitionJson: string; prompt: string; note?: string; createdAt: string; representations: CharacterRepresentation[]; isPrimary: boolean }> }>(`/projects/${encodeURIComponent(projectId)}/assets/${encodeURIComponent(assetId)}/versions`);
}

export function getUnitTimeline(projectId: string, unitId: string) {
    return http.get<UnitTimeline>(`${unitPath(projectId, unitId)}/timeline`);
}
export function saveUnitTimeline(projectId: string, unitId: string, timeline: TimelineProject, expectedRevision: number) {
    return http.put<UnitTimeline>(`${unitPath(projectId, unitId)}/timeline`, { timeline, expectedRevision });
}
export function approveShot(projectId: string, shotId: string, type: string, input: { artifactId: string; shotRevisionId: string; expectedRevision: number }) {
    return http.put<ShotApproval>(`/projects/${encodeURIComponent(projectId)}/shots/${encodeURIComponent(shotId)}/approval/${encodeURIComponent(type)}`, input);
}
export function listProjectDeliveries(projectId: string, unitId: string) {
    return http.get<{ deliveries: ProjectDelivery[] }>(`${unitPath(projectId, unitId)}/deliveries`);
}
export function createProjectDelivery(projectId: string, unitId: string, operationId: string, timelineRevision: number) {
    return http.post<ProjectDelivery>(`${unitPath(projectId, unitId)}/deliveries`, { operationId, timelineRevision });
}
export function createProductionBatch(projectId: string, unitId: string, kind: "image" | "video", shotIds: string[], operationId: string) {
    return http.post<ProductionBatch>(`${unitPath(projectId, unitId)}/generation-batches`, { kind, shotIds, operationId });
}
export function listProductionBatches(projectId: string, unitId: string) {
    return http.get<{ batches: ProductionBatch[] }>(`${unitPath(projectId, unitId)}/generation-batches`);
}
export function syncProductionOutputs(projectId: string, unitId: string) {
    return http.post(`${unitPath(projectId, unitId)}/sync-outputs`, {});
}
