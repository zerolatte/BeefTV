import { replaceProjectUnitShots, type ProjectDetail } from "@/services/api/projects";
import type { StoryboardRow } from "@/types/canvas";
import { chapterStoryboardReplaceImpact, storyboardRowsToProjectShots } from "./chapter-storyboard-production";

export type PendingChapterStoryboard = {
    projectId: string;
    chapterId: string;
    taskId: string;
    rows: StoryboardRow[];
};

export function createChapterStoryboardPreview(detail: ProjectDetail, pending: PendingChapterStoryboard) {
    const chapter = detail.units.find((unit) => unit.id === pending.chapterId);
    if (pending.projectId !== detail.project.id || !chapter || !pending.taskId || !pending.rows.length) {
        throw new Error("分镜结果与当前项目或章节不匹配，请刷新后重新核对");
    }
    // 打开预览时冻结实际写入内容；确认期间的项目刷新不能替换版本或资产引用。
    const snapshot = {
        projectId: pending.projectId,
        chapterId: pending.chapterId,
        chapterTitle: chapter.title,
        sourceTaskId: pending.taskId,
        expectedRevision: detail.project.revision,
        expectedShotIds: detail.shots.filter((shot) => shot.unitId === chapter.id).map((shot) => shot.id),
        shots: storyboardRowsToProjectShots(pending.rows, detail),
        impact: chapterStoryboardReplaceImpact(detail, chapter.id),
        assetLabels: Object.fromEntries(detail.assets.flatMap((asset) => asset.primaryVersionId ? [[asset.primaryVersionId, asset.title]] : [])),
    };
    let submitting = false;
    let closed = false;
    return {
        snapshot,
        dismiss() {
            if (submitting) return false;
            closed = true;
            return true;
        },
        async confirm() {
            if (submitting || closed) return null;
            submitting = true;
            try {
                await replaceProjectUnitShots(snapshot.projectId, snapshot.chapterId, snapshot.shots, snapshot.expectedShotIds, snapshot.expectedRevision, {
                    sourceTaskId: snapshot.sourceTaskId,
                });
                closed = true;
                return snapshot.shots.length;
            } finally {
                submitting = false;
            }
        },
    };
}

export type ChapterStoryboardPreview = ReturnType<typeof createChapterStoryboardPreview>;
