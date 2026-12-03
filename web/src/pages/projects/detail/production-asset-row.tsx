import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Select } from "antd";
import { Box } from "lucide-react";
import { listProductionAssetVersions } from "@/services/api/project-production";
import type { ProjectAsset, ShotAssetReference } from "@/services/api/projects";

export function ProductionAssetRow({ projectId, asset, reference, changing, onToggle, preview }: {
    projectId: string;
    asset: ProjectAsset;
    reference?: ShotAssetReference;
    changing: boolean;
    preview: string;
    onToggle: (asset: ProjectAsset, reference?: ShotAssetReference) => void;
}) {
    const [open, setOpen] = useState(false);
    const [versionId, setVersionId] = useState(asset.primaryVersionId);
    const versions = useQuery({
        queryKey: ["project", projectId, "asset-versions", asset.id],
        queryFn: () => listProductionAssetVersions(projectId, asset.id),
        enabled: open,
    });
    const boundVersion = reference?.referencedVersion?.version;
    return <div>
        <button type="button" className={`workflow-asset-row ${reference ? "is-active" : ""}`} disabled={changing || !versionId} aria-pressed={!!reference} onClick={() => onToggle({ ...asset, primaryVersionId: versionId }, reference)}>
            <span className="workflow-asset-thumb">{preview ? <img src={preview} alt="" loading="lazy" /> : <Box />}</span>
            <span className="min-w-0 flex-1"><strong title={asset.title}>{asset.title}</strong><small>{reference ? `已固定${boundVersion ? ` v${boundVersion}` : "版本"} · 点击取消` : "选择版本后点击绑定"}</small></span>
        </button>
        {!reference && <Select aria-label={`${asset.title}的引用版本`} className="mb-2 w-full" size="small" value={versionId} onChange={setVersionId} onOpenChange={setOpen} loading={versions.isFetching} disabled={changing}
            options={versions.data?.versions.map(version => ({ value: version.id, label: `v${version.version}${version.note ? ` · ${version.note}` : ""}` })) || [{ value: asset.primaryVersionId, label: `当前版本 v${Math.max(1, asset.versionCount)}` }]}
            notFoundContent={versions.isError ? "版本读取失败，请重新展开" : "没有可用版本"} />}
        {versions.isError && <p role="alert" className="text-xs text-[var(--user-ink-muted)]">版本读取失败，请重新展开后重试</p>}
    </div>;
}
