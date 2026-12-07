import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Dropdown } from "antd";
import { Check, ChevronDown, Sparkles } from "lucide-react";
import { PaginationBar } from "@/components/layout/workspace-page";
import { confirmProjectAssetCandidates, resolveProjectAssetCandidates, type AssetSelection } from "@/services/api/project-asset-generation";
import type { ProjectAsset, ProjectAssetCandidate } from "@/services/api/projects";
import { ProjectAssetSelectionBar } from "./project-asset-selection-bar";
import { assetSelectionCount, emptyAssetSelection, freezeAssetSelection, isAssetSelected, setAssetSelectionItems } from "./project-asset-selection";
import { categoryLabel } from "./shared";

export function ProjectAssetCandidates({ projectId, candidates, total, category, query, characterAssets, page, pageSize, confirmingId, loading, onPageChange, onConfirm, onRefresh }: {
    projectId: string;
    candidates: ProjectAssetCandidate[];
    total: number;
    category?: string;
    query?: string;
    characterAssets: ProjectAsset[];
    page: number;
    pageSize: number;
    confirmingId: string;
    loading?: boolean;
    onPageChange: (page: number) => void;
    onConfirm: (candidateId: string, assetId?: string) => void;
    onRefresh: () => void;
}) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [selection, setSelection] = useState<AssetSelection>(emptyAssetSelection);
    useEffect(() => { setSelection(emptyAssetSelection()); }, [projectId, category, query]);
    const confirm = useMutation({
        mutationFn: async (chosen: AssetSelection) => {
            const frozen = await freezeAssetSelection(chosen, (selection) => resolveProjectAssetCandidates(projectId, selection));
            // 先保存本次固定名单，确认响应丢失后重试也不包含新出现的候选。
            setSelection(frozen);
            return confirmProjectAssetCandidates(projectId, frozen);
        },
        onSuccess: (receipt) => {
            setSelection({ mode: "ids", ids: receipt.results.filter((item) => item.status === "failed").map((item) => item.candidateId) });
            void client.invalidateQueries({ queryKey: ["project", projectId, "asset-candidates"] });
            void client.invalidateQueries({ queryKey: ["project", projectId, "assets"] });
            onRefresh();
            const copy = `已确认 ${receipt.confirmedCount} 项${receipt.alreadyConfirmedCount ? `，${receipt.alreadyConfirmedCount} 项此前已确认` : ""}${receipt.failedCount ? `，${receipt.failedCount} 项未完成` : ""}`;
            if (receipt.failedCount) message.warning(copy); else message.success(copy);
        },
    });
    const busy = confirm.isPending || Boolean(confirmingId) || loading;
    const count = assetSelectionCount(selection, total);
    return <section className="project-asset-candidates" aria-label={`待确认${category ? categoryLabel(category) : "资产"}`}>
        <div className="project-asset-section-heading"><h3><Sparkles className="size-4" />剧情识别出的{category ? categoryLabel(category) : "资产"}</h3><span>{total} 个待确认</span></div>
        <ProjectAssetSelectionBar label="候选" selection={selection} onChange={setSelection} pageIds={candidates.map((item) => item.id)} total={total} filter={{ category, query }} disabled={busy}>
            <Button icon={<Check className="size-3.5" />} disabled={!count || Boolean(confirmingId) || loading} loading={confirm.isPending} onClick={() => confirm.mutate(selection)}>批量确认（{count}）</Button>
        </ProjectAssetSelectionBar>
        <p className="project-asset-muted">确认会将候选加入资产库，不会自动生成图片。</p>
        {confirm.isError ? <p role="alert" className="project-asset-error">{confirm.error.message}</p> : null}
        {confirm.data?.failedCount ? <details className="project-asset-confirmation-errors"><summary>{confirm.data.failedCount} 项未完成，查看原因</summary><ul>{confirm.data.results.filter((item) => item.status === "failed").map((item) => <li key={item.candidateId}>{candidates.find((candidate) => candidate.id === item.candidateId)?.name || "候选资产"}：{item.error || "确认失败，请刷新后重试"}</li>)}</ul></details> : null}
        <div className="project-asset-candidate-grid">{candidates.map((candidate) => <article key={candidate.id} className="project-asset-candidate-card" data-state={isAssetSelected(selection, candidate.id) ? "selected" : "idle"}>
            <Checkbox aria-label={`选择候选 ${candidate.name}`} checked={isAssetSelected(selection, candidate.id)} disabled={busy} onChange={(event) => setSelection((value) => setAssetSelectionItems(value, [candidate.id], event.target.checked))} />
            <div className="project-asset-candidate-content"><h4 title={candidate.name}>{candidate.name}</h4><p>{categoryLabel(candidate.category)} · 来自章节分析</p><div className="project-asset-candidate-actions">
                <Button type="text" size="small" icon={<Check className="size-3.5" />} loading={confirmingId === candidate.id} disabled={busy && confirmingId !== candidate.id} onClick={() => onConfirm(candidate.id)}>{candidate.category === "character" ? "确认新角色" : "确认新增"}</Button>
                {candidate.category === "character" && characterAssets.length ? <Dropdown trigger={["click"]} menu={{ items: characterAssets.map((asset) => ({ key: asset.id, label: asset.title })), onClick: ({ key }) => onConfirm(candidate.id, key) }}><Button type="text" size="small" disabled={busy}>归并到角色<ChevronDown className="size-3" /></Button></Dropdown> : null}
            </div></div>
        </article>)}</div>
        <PaginationBar current={page} pageSize={pageSize} total={total} pageSizeOptions={[pageSize]} itemLabel="项" onChange={onPageChange} />
    </section>;
}
