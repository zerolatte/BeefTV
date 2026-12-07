const definitionLabels: Record<string, string> = {
    description: "资产描述", name: "名称", role: "剧情定位", aliases: "别名", appearance: "外观特征", physique: "体态", clothing: "服装",
    personality: "性格", props: "固定道具", consistencyPrompt: "一致性约束", multiViewPrompt: "三视图要求", voiceLanguage: "语言",
    voiceAge: "声音年龄", voiceTimbre: "音色", layout: "空间布局", spatial: "空间关系", spatialLayout: "空间布局", environment: "环境",
    lighting: "光照", material: "材质", materials: "材质", shape: "形状", purpose: "用途", details: "细节", visualPrompt: "视觉要求",
    timeOfDay: "时段", location: "位置", color: "颜色", colors: "配色", atmosphere: "氛围", size: "尺寸", era: "时代", style: "风格",
};

export type AssetDefinitionField = { path: string[]; label: string; value: string; list: boolean; editable: boolean };

export function assetDefinitionFields(definition: Record<string, unknown>): AssetDefinitionField[] {
    const fields: AssetDefinitionField[] = [];
    const visit = (object: Record<string, unknown>, parents: string[] = []) => {
        for (const [key, value] of Object.entries(object)) {
            if (key === "prompt") continue;
            const path = [...parents, key];
            const label = path.map((item) => definitionLabels[item] || item).join(" · ");
            if (typeof value === "string") fields.push({ path, label, value, list: false, editable: true });
            else if (Array.isArray(value) && value.every((item) => typeof item === "string")) fields.push({ path, label, value: value.join("\n"), list: true, editable: true });
            else if (value && typeof value === "object" && !Array.isArray(value)) visit(value as Record<string, unknown>, path);
            else if (typeof value === "number" || typeof value === "boolean") fields.push({ path, label, value: typeof value === "boolean" ? value ? "是" : "否" : String(value), list: false, editable: false });
        }
    };
    visit(definition);
    if (!fields.some((field) => field.path.length === 1 && field.path[0] === "description")) fields.unshift({ path: ["description"], label: definitionLabels.description, value: "", list: false, editable: true });
    return fields;
}

export function updateAssetDefinition(definition: Record<string, unknown>, fields: AssetDefinitionField[], values: Record<string, string>): Record<string, unknown> {
    const next = structuredClone(definition);
    // 生成提示词由版本字段保存，避免与定义中的旧提示词重复拼接。
    delete next.prompt;
    for (const [index, field] of fields.entries()) {
        if (!field.editable) continue;
        let target = next;
        for (const key of field.path.slice(0, -1)) {
            if (!target[key] || typeof target[key] !== "object") target[key] = {};
            target = target[key] as Record<string, unknown>;
        }
        const value = values[String(index)] ?? field.value;
        target[field.path[field.path.length - 1]] = field.list ? value.split(/\r?\n/).map((item) => item.trim()).filter(Boolean) : value.trim();
    }
    return next;
}
