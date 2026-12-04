export type ChapterSubmission = { projectId: string; chapterId: string };

export function createChapterSubmissionLock() {
    const active = new Map<string, ChapterSubmission>();
    const key = (projectId: string, chapterId: string) => JSON.stringify([projectId, chapterId]);
    return {
        acquire(projectId: string, chapterId: string) {
            const owner = key(projectId, chapterId);
            if (active.has(owner)) return null;
            const submission = { projectId, chapterId };
            active.set(owner, submission);
            return submission;
        },
        release(submission: ChapterSubmission) {
            const owner = key(submission.projectId, submission.chapterId);
            if (active.get(owner) !== submission) return false;
            active.delete(owner);
            return true;
        },
    };
}
