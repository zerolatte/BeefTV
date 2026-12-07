import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Form, Input } from "antd";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { adoptProjectAssetVersion, createProjectAssetVersion, type ProjectAsset } from "@/services/api/projects";
import { listProductionAssetVersions } from "@/services/api/project-production";
import { resourceFileUrl } from "@/services/api/resources";
import { categoryLabel } from "./shared";
import { assetDefinitionFields, updateAssetDefinition } from "./project-asset-definition";

type AssetVersion = Awaited<ReturnType<typeof listProductionAssetVersions>>["versions"][number];

export function assetVersionDefinition(version?: Pick<AssetVersion, "definitionJson">): Record<string, unknown> {
    if (!version?.definitionJson) return {};
    try { const value = JSON.parse(version.definitionJson); return value && typeof value === "object" && !Array.isArray(value) ? value : {}; }
    catch { return {}; }
}

export function ProjectAssetVersionEditor({ projectId, assetId, asset: initialAsset, onClose, onGenerate }: {
    projectId: string;
    assetId: string;
    asset?: ProjectAsset;
    onClose: () => void;
    onGenerate: (assetId: string) => void;
}) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [selectedId, setSelectedId] = useState("");
    const [form] = Form.useForm<{ fields: Record<string, string>; prompt: string; note: string }>();
    const query = useQuery({ queryKey: ["project", projectId, "asset-versions", assetId], queryFn: () => listProductionAssetVersions(projectId, assetId) });
    const asset = query.data?.asset || initialAsset;
    const versions = query.data?.versions || [];
    const primary = versions.find((item) => item.isPrimary);
    const selected = versions.find((item) => item.id === selectedId) || primary || versions[0];
    const definition = assetVersionDefinition(selected);
    const fields = assetDefinitionFields(definition);
    useEffect(() => {
        if (!selected) return;
        const value = assetVersionDefinition(selected);
        form.setFieldsValue({ fields: Object.fromEntries(assetDefinitionFields(value).map((field, index) => [String(index), field.value])), prompt: selected.prompt || (typeof value.prompt === "string" ? value.prompt : ""), note: selected.note || "" });
    }, [selected?.id, form]);
    const invalidate = () => {
        void client.invalidateQueries({ queryKey: ["project", projectId, "asset-versions", assetId] });
        void client.invalidateQueries({ queryKey: ["project", projectId, "assets"] });
    };
    const save = useMutation({
        mutationFn: async () => {
            if (!primary || !selected?.isPrimary) throw new Error("请先采用要编辑的版本");
            const values = await form.validateFields();
            const result = await createProjectAssetVersion(projectId, assetId, { expectedPrimaryVersionId: primary.id, definitionJson: JSON.stringify(updateAssetDefinition(definition, fields, values.fields)), prompt: values.prompt.trim(), note: values.note.trim() });
            return result.version;
        },
        onSuccess: (version) => { setSelectedId(version.id); invalidate(); message.success("设定已保存并采用新版本"); },
    });
    const adopt = useMutation({
        mutationFn: async () => {
            if (!primary || !selected) throw new Error("请选择有效版本");
            return adoptProjectAssetVersion(projectId, assetId, selected.id, primary.id);
        },
        onSuccess: () => { invalidate(); message.success("已采用该版本与封面，已有镜头引用保留原版本"); },
    });
    const busy = save.isPending || adopt.isPending;
    const cover = selected?.representations?.find((item) => item.role === "primary") || selected?.representations?.find((item) => item.role === "turnaround_sheet") || selected?.representations?.[0];
    const editable = asset?.category !== "character";
    return <AppModal flush open title={`${asset?.title || "资产"} · 设定与版本`} classNames={{ header: "sr-only" }} footer={null} onCancel={busy ? undefined : onClose} closable={!busy} maskClosable={!busy} width={900} className="project-asset-dialog">
        <div className="project-asset-dialog-shell">
            <header><h2>{asset?.title || "资产"} · 设定与版本</h2><p>{asset ? categoryLabel(asset.category) : "资产"} · 保存设定会创建并采用新版本；已有镜头引用保持原版本。</p></header>
            <div className="project-asset-dialog-body">
                {query.isLoading ? <p>正在读取资产版本…</p> : null}
                {query.isError || save.isError || adopt.isError ? <p role="alert" className="project-asset-error">{query.error?.message || save.error?.message || adopt.error?.message}</p> : null}
                {selected ? <div className="project-asset-version-layout">
                    <div className="project-asset-version-editor">
                        {cover ? <img className="project-asset-version-cover" src={resourceFileUrl(cover.resourceId)} alt={`${asset?.title || "资产"} v${selected.version}`} /> : <div className="project-asset-version-empty">这个版本尚未生成图片</div>}
                        {editable ? <Form form={form} layout="vertical" disabled={busy || !selected.isPrimary}>
                            {!selected.isPrimary ? <p className="project-asset-muted">当前正在预览历史版本，采用后可编辑设定。</p> : null}
                            {fields.map((field, index) => <Form.Item key={field.path.join(".")} name={["fields", String(index)]} label={field.label} extra={field.list ? "每行一项" : undefined}><Input.TextArea rows={field.value.length > 120 ? 4 : 2} readOnly={!field.editable} /></Form.Item>)}
                            <Form.Item name="prompt" label="生成提示词"><Input.TextArea rows={4} placeholder="补充构图、光线和需要保持一致的特征" /></Form.Item>
                            <Form.Item name="note" label="版本备注"><Input maxLength={300} /></Form.Item>
                        </Form> : <p className="project-asset-muted">角色设定可从角色卡的编辑入口调整，这里可预览和采用生成版本。</p>}
                    </div>
                    <aside className="project-asset-version-history" aria-label="资产版本列表"><h3>版本列表</h3>{versions.map((version) => <button type="button" key={version.id} aria-pressed={selected.id === version.id} disabled={busy} onClick={() => setSelectedId(version.id)}><strong>v{version.version}{version.isPrimary ? " · 当前采用" : ""}</strong><span>{version.representations?.length ? "已有图片" : "尚无图片"}{version.note ? ` · ${version.note}` : ""}</span></button>)}</aside>
                </div> : null}
            </div>
            <footer>
                <Button disabled={busy} onClick={onClose}>关闭</Button>
                {editable && selected?.isPrimary ? <Button loading={save.isPending} disabled={adopt.isPending} onClick={() => save.mutate()}>保存设定新版本</Button> : null}
                {selected && !selected.isPrimary ? <Button type="primary" loading={adopt.isPending} disabled={save.isPending} onClick={() => adopt.mutate()}>采用此版本与封面</Button> : null}
                {selected?.isPrimary ? <Button type="primary" disabled={busy} onClick={() => { onClose(); onGenerate(assetId); }}>生成新版本</Button> : null}
            </footer>
        </div>
    </AppModal>;
}
