import { canonicalize } from "json-canonicalize";

/** 按 JSON 内容比较，忽略对象键顺序；保留数组顺序、空值语义和未变化实体的引用快路径。 */
export function sameCanvasDocumentValue(left: unknown, right: unknown): boolean {
    if (left === right) return true;
    if (Array.isArray(left) && Array.isArray(right)) {
        if (left.length !== right.length) return false;
        for (let index = 0; index < left.length; index++) {
            if (left[index] === right[index]) continue;
            // The wrapper preserves JSON array rules for holes/undefined/null.
            if (canonicalize([left[index]]) !== canonicalize([right[index]])) return false;
        }
        return true;
    }
    return canonicalize(left) === canonicalize(right);
}

/** A project may contain other fields; only compare the proposed editor patch. */
export function canvasDocumentMatchesFields(document: object, fields: object): boolean {
    const current = document as Record<string, unknown>;
    return Object.entries(fields).every(([key, value]) => sameCanvasDocumentValue(current[key], value));
}
