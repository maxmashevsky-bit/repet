"use client";

import { useEffect, useMemo, useState } from "react";
import type { ExerciseAnswer } from "../api/exercises";
import { answerDraftKey, readAnswerDraft, removeAnswerDraft, writeAnswerDraft, type AnswerDraftInput, type AnswerDraftScope } from "./answer-drafts";

export const draftStorageWarning = "Не удалось сохранить черновик на этом устройстве.";

export function useAnswerDraft(scope: AnswerDraftScope | null, initialAnswer: ExerciseAnswer) {
  const { userID, runID, versionID, exerciseID, baseAttemptID } = scope ?? {};
  const identity = useMemo(() => {
    if (!userID || !runID || !versionID || !exerciseID || baseAttemptID === undefined) return null;
    const scope = { userID, runID, versionID, exerciseID, baseAttemptID };
    return { scope, key: answerDraftKey(scope) };
  }, [userID, runID, versionID, exerciseID, baseAttemptID]);
  const key = identity?.key ?? null;
  const [view, setView] = useState<{ key: string | null; ready: boolean; draft: AnswerDraftInput | null; warning: string }>({ key, ready: key === null, draft: null, warning: "" });
  if (view.key !== key) setView({ key, ready: key === null, draft: null, warning: "" });
  const current = view.key === key ? view : undefined;

  useEffect(() => {
    if (!identity) return;
    // Read only in the browser and never show the previous scope's draft while loading.
    const frame = requestAnimationFrame(() => {
      try { setView({ key: identity.key, ready: true, draft: readAnswerDraft(identity.scope), warning: "" }); }
      catch { setView({ key: identity.key, ready: true, draft: null, warning: draftStorageWarning }); }
    });
    return () => cancelAnimationFrame(frame);
  }, [identity]);

  const draft = current?.draft;
  const answer = draft?.answer ?? initialAnswer;
  function save(input: AnswerDraftInput) {
    let warning = "";
    if (identity) {
      try { writeAnswerDraft(identity.scope, input); }
      catch { warning = draftStorageWarning; }
    }
    setView({ key, ready: true, draft: input, warning });
  }
  function prepare() {
    const requestID = draft?.requestID ?? crypto.randomUUID();
    save({ answer, requestID });
    return requestID;
  }
  function confirm(requestID: string) {
    let warning = "";
    if (identity) {
      try {
        if (readAnswerDraft(identity.scope)?.requestID === requestID) removeAnswerDraft(identity.scope);
      } catch { warning = draftStorageWarning; }
    }
    setView(current => current.key === key && current.draft?.requestID === requestID ? { key, ready: true, draft: null, warning } : current);
  }

  return { key, answer, ready: key === null || Boolean(current?.ready), dirty: Boolean(draft), pending: Boolean(draft?.requestID), warning: current?.warning ?? "", change: (answer: ExerciseAnswer) => save({ answer, requestID: null }), prepare, confirm };
}
