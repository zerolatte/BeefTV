import type { AssetSelection } from "@/services/api/project-asset-generation";

export const emptyAssetSelection = (): AssetSelection => ({ mode: "ids", ids: [] });

export function isAssetSelected(selection: AssetSelection, id: string) {
    return selection.mode === "filter" ? !(selection.excludedIds || []).includes(id) : (selection.ids || []).includes(id);
}

export function assetSelectionCount(selection: AssetSelection, total: number) {
    return selection.mode === "filter" ? Math.max(0, total - (selection.excludedIds || []).length) : (selection.ids || []).length;
}

export function setAssetSelectionItems(selection: AssetSelection, ids: string[], selected: boolean): AssetSelection {
    const values = new Set(selection.mode === "filter" ? selection.excludedIds : selection.ids);
    for (const id of ids) {
        if (selected === (selection.mode === "ids")) values.add(id);
        else values.delete(id);
    }
    return selection.mode === "filter" ? { ...selection, excludedIds: [...values] } : { mode: "ids", ids: [...values] };
}

export function assetGenerationCategory(category: string) {
    return category === "character" || category === "environment" || category === "prop";
}

export async function freezeAssetSelection(selection: AssetSelection, resolve: (selection: AssetSelection) => Promise<{ ids: string[] }>): Promise<AssetSelection> {
    const ids = selection.mode === "ids" ? selection.ids || [] : (await resolve(selection)).ids;
    return { mode: "ids", ids: [...new Set(ids)] };
}
