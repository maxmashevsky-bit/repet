"use client";

import { useRef, useState } from "react";
import { ApiError, productApi } from "../../shared/api/client";
import type { Assignment } from "../../shared/api/types";
import { useAnswerDraft } from "../../shared/lib/use-answer-draft";

const refreshMessage = "Задание изменилось. Обновите страницу перед отправкой.";

export function useAssignmentAnswer(assignment: Assignment | null, studentID: string | null) {
  const open = !assignment?.read_only && (assignment?.status === "assigned" || assignment?.status === "revision");
  const scope = assignment?.kind === "text" && assignment.student_id === studentID && open ? {
    userID: studentID,
    runID: assignment.id,
    versionID: assignment.html?.version_id ?? "text",
    exerciseID: "assignment-answer",
    baseAttemptID: String(assignment.submission_revision),
  } : null;
  const draft = useAnswerDraft(scope, { value: assignment?.answer ?? "" });
  const [submission, setSubmission] = useState<{ key: string; state: "sending" | "sent" | "failed"; error?: unknown; answer?: string }>();
  const current = submission?.key === draft.key ? submission : undefined;
  const inFlight = useRef(false);
  const [selection, setSelection] = useState<{ key: typeof draft.key; files: File[] }>();
  const files = selection?.key === draft.key ? selection?.files ?? [] : [];
  const savedFiles = assignment?.files?.filter(file => file.purpose === "submission") ?? [];
  const answer = draft.answer.value ?? "";
  const busy = submission?.state === "sending";
  const sent = current?.state === "sent";
  const editable = Boolean(scope && draft.ready && !busy && !sent);

  const canSubmit = editable && Boolean(answer.trim() || files.length || savedFiles.length);

  async function submit() {
    const key = draft.key;
    if (!assignment || !key || !canSubmit || inFlight.current) return false;
    inFlight.current = true;
    setSubmission({ key, state: "sending" });
    async function sameSubmission(latest: Assignment) {
      if (!assignment || latest.id !== assignment.id || latest.student_id !== studentID ||
        latest.submission_revision !== assignment.submission_revision + 1 || latest.answer !== answer.trim()) return false;
      const incoming = latest.files?.filter(file => file.purpose === "submission") ?? [];
      if (!files.length) return incoming.length === savedFiles.length && incoming.every((file, i) => file.id === savedFiles[i].id);
      if (incoming.length !== files.length || !crypto.subtle) return false;
      const matches = await Promise.all(files.map(async (file, i) => {
        const stored = incoming[i];
        if (file.name.trim() !== stored.filename || (!stored.source_sha256 && file.size !== stored.size)) return false;
        const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", await file.arrayBuffer()));
        return Array.from(digest, byte => byte.toString(16).padStart(2, "0")).join("") === (stored.source_sha256 ?? stored.sha256);
      }));
      return matches.every(Boolean);
    }
    try {
      const requestID = draft.prepare();
      // Text submissions have no nonce on the wire. Check the server before retrying a possibly committed write.
      let accepted = false;
      if (draft.pending) {
        const latest = await productApi.assignment(assignment.id);
        accepted = await sameSubmission(latest);
        if (!accepted && (latest.id !== assignment.id || latest.student_id !== studentID || latest.submission_revision !== assignment.submission_revision || latest.status !== assignment.status)) {
          throw new Error(refreshMessage);
        }
      }
      if (!accepted) {
        try { await productApi.submitAssignment(assignment.id, answer, assignment.submission_revision, files); }
        catch (error) {
          const latest = await productApi.assignment(assignment.id).catch(() => null);
          if (!latest || !await sameSubmission(latest)) {
            if (error instanceof ApiError && error.status === 409) throw new Error(refreshMessage);
            throw error;
          }
        }
      }
      draft.confirm(requestID);
      setSelection(undefined);
      setSubmission({ key, state: "sent", answer: answer.trim() });
      return true;
    } catch (error) {
      setSubmission({ key, state: "failed", error });
      return false;
    } finally { inFlight.current = false; }
  }

  function change(value: string) {
    if (!editable || inFlight.current) return;
    setSubmission(undefined);
    draft.change({ value });
  }

  function changeFiles(files: File[]) {
    if (!editable || inFlight.current) return;
    setSubmission(undefined);
    setSelection({ key: draft.key, files });
  }

  return { files, changeFiles, canSubmit, hasSavedFiles: savedFiles.length > 0, answer: current?.answer ?? answer, change, submit, editable, sent, warning: draft.warning, error: current?.error };
}
