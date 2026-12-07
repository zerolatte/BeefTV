import { Button, Checkbox } from "antd";
import type { ReactNode } from "react";
import type { AssetSelection } from "@/services/api/project-asset-generation";
import { assetSelectionCount, emptyAssetSelection, isAssetSelected, setAssetSelectionItems } from "./project-asset-selection";

export function ProjectAssetSelectionBar({ label, selection, onChange, pageIds, total, filter, disabled, children }: {
    label: string;
    selection: AssetSelection;
    onChange: (selection: AssetSelection) => void;
    pageIds: string[];
    total: number;
    filter: AssetSelection["filter"];
    disabled?: boolean;
    children?: ReactNode;
}) {
    const pageSelected = pageIds.filter((id) => isAssetSelected(selection, id)).length;
    const count = assetSelectionCount(selection, total);
    return <div className="project-asset-selection-bar" aria-label={`${label}批量操作`}>
        <Checkbox checked={pageIds.length > 0 && pageSelected === pageIds.length} indeterminate={pageSelected > 0 && pageSelected < pageIds.length} disabled={disabled || !pageIds.length} onChange={(event) => onChange(setAssetSelectionItems(selection, pageIds, event.target.checked))}>选择本页{label}</Checkbox>
        <span className="project-asset-selection-count">已选 {count} 项{selection.mode === "filter" ? "（跨页）" : ""}</span>
        {selection.mode === "ids" && pageIds.length > 0 && pageSelected === pageIds.length && total > pageIds.length ? <Button size="small" type="link" disabled={disabled} onClick={() => onChange({ mode: "filter", filter, excludedIds: [] })}>选择全部筛选结果（{total}）</Button> : null}
        {count ? <Button type="text" size="small" disabled={disabled} onClick={() => onChange(emptyAssetSelection())}>清空选择</Button> : null}
        <div className="project-asset-selection-actions">{children}</div>
    </div>;
}
