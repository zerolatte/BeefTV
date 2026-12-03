import { Button } from "antd";
import { Sparkles } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { Callout } from "@/components/ui/product/callout/callout";
import { projectStoryAction, type ProjectStoryAction, type ProjectStoryState } from "./project-story-session";

export function ProjectStoryDialog({ open, state, modelLabel, onClose, onAction, onOpenProject }: {
    open: boolean; state: ProjectStoryState | null; modelLabel: string; onClose: () => void;
    onAction: (action: ProjectStoryAction) => void; onOpenProject: () => void;
}) {
    if (!state) return null;
    const action = projectStoryAction(state);
    return <AppModal flush scrollBody className="library-modal" open={open} onCancel={onClose} footer={null} width={760}>
        <div className="flex flex-col gap-4 p-5">
            <h2 className="text-base font-medium">AI 生成章节</h2>
            <div className="app-story-generating-head">
                <span className="app-story-generating-mark"><Sparkles className="size-4" /></span>
                <span role="status" className="min-w-0 flex-1">{state.busy ? state.status : state.completed ? "章节已保存" : "生成未完成，内容已保留"}</span>
                {modelLabel ? <span className="app-story-generating-model" title={modelLabel}>{modelLabel}</span> : null}
            </div>
            {state.busy ? <div className="app-story-generating-progress" aria-hidden="true" /> : null}
            <div className="app-story-generating-story">
                <span>故事起点</span>
                <p className="[overflow-wrap:anywhere]">{state.input.story}</p>
                <span>{state.input.chapterCount} 章 · 每章约 {state.input.wordCount} 字 · {state.input.structure} · {state.input.perspective}</span>
            </div>
            {state.error ? <Callout tone="error" title="本次生成未完成" role="alert" className="whitespace-pre-wrap [overflow-wrap:anywhere]">{state.error}</Callout> : null}
            {state.projectId ? <p>项目已保存。继续操作会复用此项目，原任务和已输出内容都会保留。</p> : null}
            <div className="app-story-generating-preview">
                <div className="app-story-generating-preview-head"><span>实时草稿</span><em>{state.busy ? "接收中" : state.preview ? "已保留" : "暂无输出"}</em></div>
                <div className="whitespace-pre-wrap p-3 text-sm [overflow-wrap:anywhere]">{state.preview || "尚未收到章节内容"}</div>
            </div>
            <div className="flex flex-wrap justify-end gap-2">
                <Button onClick={onClose}>{state.busy ? "收起进度" : "关闭"}</Button>
                {state.projectId ? <Button disabled={state.busy} onClick={onOpenProject}>打开已创建项目</Button> : null}
                {action ? <Button type="primary" onClick={() => onAction(action.kind)}>{action.label}</Button> : null}
            </div>
        </div>
    </AppModal>;
}
