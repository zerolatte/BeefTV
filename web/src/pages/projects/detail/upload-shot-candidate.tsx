import { useRef, useState } from "react";
import { App, Button } from "antd";
import { uploadResourceFile } from "@/services/api/resources";
import { http } from "@/services/api/request";
import type { ProjectShot } from "@/services/api/projects";

export function UploadShotCandidate({ projectId, shot, type, onRefresh }: { projectId: string; shot: ProjectShot; type: string; onRefresh: () => Promise<void> }) {
    const { message } = App.useApp();
    const input = useRef<HTMLInputElement>(null);
    const [busy, setBusy] = useState(false);
    const upload = async (file: File) => {
        if (busy) return;
        setBusy(true);
        try {
            const resource = await uploadResourceFile(file, type === "video" ? "video" : "image");
            await http.post(`/projects/${encodeURIComponent(projectId)}/shots/${encodeURIComponent(shot.id)}/candidates/${encodeURIComponent(type)}`, { resourceId: resource.id, shotRevisionId: shot.currentRevisionId });
            await onRefresh();
            message.success("已加入候选，请预览后定稿");
        } catch (error) { message.error(error instanceof Error ? error.message : "上传候选失败"); }
        finally { setBusy(false); }
    };
    return <>
        <input ref={input} type="file" hidden accept={type === "video" ? "video/*" : "image/*"} onChange={event => { const file = event.target.files?.[0]; event.target.value = ""; if (file) void upload(file); }} />
        <Button loading={busy} onClick={() => input.current?.click()}>上传{type === "video" ? "视频" : "图片"}候选</Button>
        <Button disabled={busy} onClick={() => {
            setBusy(true);
            void http.post(`/projects/${encodeURIComponent(projectId)}/shots/${encodeURIComponent(shot.id)}/apply-style`, { shotRevisionId: shot.currentRevisionId })
                .then(onRefresh).then(() => message.success("已应用项目风格，请复核已有定稿"))
                .catch(error => message.error(error.message)).finally(() => setBusy(false));
        }}>将项目风格应用到此镜头</Button>
    </>;
}
