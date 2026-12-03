import { useEffect, useRef, useState } from "react";
import type { FormInstance } from "antd";
import { normalizeDefaultShotTitle } from "@/lib/shot-label";
import type { ProjectShot, ShotRevision, ShotRevisionInput } from "@/services/api/projects";
import { ensureShotAssetMentionPrompt } from "./workflow-shot-references";

export type ShotEditorValues = Omit<ShotRevisionInput, "durationMs"> & { title: string; durationSeconds: number };
type MentionReferences = Parameters<typeof ensureShotAssetMentionPrompt>[1];
export type ShotEditorDraft = { scope: string; values: ShotEditorValues; dirty: boolean };

export function shotEditorValues(shot: ProjectShot | undefined, revision: ShotRevision | undefined, index: number): ShotEditorValues {
    return {
        title: normalizeDefaultShotTitle(shot?.title, Math.max(0, index)),
        plotDescription: revision?.plotDescription || shot?.description || "",
        action: revision?.action || "",
        dialogue: revision?.dialogue || "",
        shotSize: revision?.shotSize || "",
        cameraAngle: revision?.cameraAngle || "",
        cameraMovement: revision?.cameraMovement || "",
        durationSeconds: Math.max(0.5, (revision?.durationMs || shot?.durationMs || 3000) / 1000),
        imagePrompt: revision?.imagePrompt || "",
        videoPrompt: revision?.videoPrompt || "",
        negativePrompt: revision?.negativePrompt || "",
        continuityNotes: revision?.continuityNotes || "",
    };
}

function sameValues(left: ShotEditorValues, right: ShotEditorValues) {
    const fields = Object.keys({ ...left, ...right }) as Array<keyof ShotEditorValues>;
    return fields.every(field => left[field] === right[field]);
}

export function refreshShotDraft(current: ShotEditorDraft | undefined, scope: string, serverValues: ShotEditorValues, references: MentionReferences, hasRevision: boolean): ShotEditorDraft {
    const keepDraft = current?.scope === scope && current.dirty;
    const source = keepDraft ? current.values : serverValues;
    const videoPrompt = ensureShotAssetMentionPrompt(source.videoPrompt || "", references);
    return {
        scope,
        values: { ...source, videoPrompt },
        dirty: Boolean(keepDraft || !hasRevision || videoPrompt !== serverValues.videoPrompt),
    };
}

export function acknowledgeShotDraft(current: ShotEditorDraft, saved: Pick<ShotEditorDraft, "scope" | "values">): ShotEditorDraft {
    if (current.scope !== saved.scope || !sameValues(current.values, saved.values)) return current;
    return { ...current, dirty: false };
}

export function useShotEditorDraft(form: FormInstance<ShotEditorValues>, scope: string, shot: ProjectShot | undefined, revision: ShotRevision | undefined, index: number, references: MentionReferences) {
    const session = useRef<ShotEditorDraft | undefined>(undefined);
    const [dirty, setDirty] = useState(false);
    useEffect(() => {
        const previous = session.current;
        const next = refreshShotDraft(previous, scope, shotEditorValues(shot, revision, index), references, Boolean(revision));
        session.current = next;
        if (!previous || previous.scope !== scope || !sameValues(previous.values, next.values)) form.setFieldsValue(next.values);
        setDirty(next.dirty);
    }, [form, scope, shot, revision, index, references]);
    return {
        dirty,
        changed: () => {
            session.current = { scope, values: form.getFieldsValue(true), dirty: true };
            setDirty(true);
        },
        saved: (savedScope: string, values: ShotEditorValues) => {
            if (!session.current) return;
            session.current = acknowledgeShotDraft(session.current, { scope: savedScope, values });
            setDirty(session.current.dirty);
        },
    };
}

export function shotRevisionInput(values: ShotEditorValues): ShotRevisionInput {
    const { title: _title, durationSeconds, ...revision } = values;
    return { ...revision, durationMs: Math.round(durationSeconds * 1000) };
}
