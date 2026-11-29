"use client";

import { useRef, useState } from "react";
import { ApiError, productApi } from "../../shared/api/client";
import type { Assignment } from "../../shared/api/types";
import { useAnswerDraft } from "../../shared/lib/use-answer-draft";

const refreshMessage = "Задание изменилось. Обновите страницу перед отправкой.";

export function useAssignmentAnswer(assignment: Assignment | null, studentID: string | null) {
  const open = assignment?.status === "assigned" || assignment?.status === "revision";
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
  const answer = draft.answer.value ?? "";
  const busy = submission?.state === "sending";
  const sent = current?.state === "sent";
  const editable = Boolean(scope && draft.ready && !busy && !sent);

  async function submit() {
    const key = draft.key;
    if (!assignment || !key || !editable || inFlight.current || !answer.trim()) return false;
    inFlight.current = true;
    setSubmission({ key, state: "sending" });
    const sameSubmission = (latest: Assignment) => latest.id === assignment.id && latest.student_id === studentID && latest.submission_revision === assignment.submission_revision + 1 && latest.answer === answer.trim();
    try {
      const requestID = draft.prepare();
      // Text submissions have no nonce on the wire. Check the server before retrying a possibly committed write.
      let accepted = false;
      if (draft.pending) {
        const latest = await productApi.assignment(assignment.id);
        accepted = sameSubmission(latest);
        if (!accepted && (latest.id !== assignment.id || latest.student_id !== studentID || latest.submission_revision !== assignment.submission_revision || latest.status !== assignment.status)) {
          throw new Error(refreshMessage);
        }
      }
      if (!accepted) {
        try { await productApi.submitAssignment(assignment.id, answer, assignment.submission_revision); }
        catch (error) {
          const latest = await productApi.assignment(assignment.id).catch(() => null);
          if (!latest || !sameSubmission(latest)) {
            if (error instanceof ApiError && error.status === 409) throw new Error(refreshMessage);
            throw error;
          }
        }
      }
      draft.confirm(requestID);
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

  return { answer: current?.answer ?? answer, change, submit, editable, sent, warning: draft.warning, error: current?.error };
}
