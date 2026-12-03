import { useQuery } from "@tanstack/react-query";
import type { ShotArtifact } from "@/services/api/projects";
import { getResource, type RemoteResource } from "@/services/api/resources";
import { ArtifactStatus, formatDuration } from "./workflow-shared";

export function artifactMediaSummary(resource?: Pick<RemoteResource, "durationMs" | "width" | "height">) {
    if (!resource) return "";
    const duration = Number(resource.durationMs);
    const width = Number(resource.width);
    const height = Number(resource.height);
    return [
        Number.isFinite(duration) && duration > 0 ? formatDuration(duration) : "",
        Number.isFinite(width) && width > 0 && Number.isFinite(height) && height > 0 ? `${width} × ${height}` : "",
    ].filter(Boolean).join(" · ");
}

export function WorkflowArtifactSummary({ artifact }: { artifact?: ShotArtifact }) {
    const resourceId = artifact?.resourceId || "";
    const resource = useQuery({
        queryKey: ["resource", resourceId, "media-metadata"],
        queryFn: ({ signal }) => getResource(resourceId, { params: { metadata: "ensure" }, signal }),
        enabled: Boolean(resourceId),
        staleTime: Infinity,
    });
    const media = artifactMediaSummary(resource.data);
    return <div className="workflow-preview-summary">
        <div className="flex items-center justify-between gap-2"><span className="text-xs font-medium">当前预览产物</span><ArtifactStatus artifact={artifact} compact /></div>
        <div className="mt-1 text-xs text-[var(--user-ink-muted)]">{artifact
            ? `${media || (resource.isPending ? "正在读取媒体规格" : resource.isError ? "媒体规格读取失败" : "媒体规格未提供")} · v${artifact.version}`
            : "当前镜头还没有生成产物"}</div>
    </div>;
}
