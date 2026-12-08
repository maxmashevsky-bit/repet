"use client";

import { useState } from "react";
import { ApiError, productApi } from "../../shared/api/client";
import type { Assignment } from "../../shared/api/types";
import { useWorkspace } from "../app-shell/AppShell";
import { LibraryError } from "../material-library/LibraryUI";
import { AssignmentFileLinks } from "./AssignmentFiles";

export function AssignmentReview({ assignment, changed, heading = "Ответ ученика" }: {
  assignment: Assignment;
  changed: () => void;
  heading?: string;
}) {
  const { refresh } = useWorkspace();
  const [reviewed, setReviewed] = useState(assignment);
  const [score, setScore] = useState(assignment.score ?? 0);
  const [feedback, setFeedback] = useState(assignment.feedback);
  const [busy, setBusy] = useState(false);
  const [stale, setStale] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const readOnly = assignment.read_only || reviewed.read_only;

  async function grade(revision: boolean) {
    if (busy || stale || readOnly) return;
    setBusy(true);
    setError(null);
    try {
      setReviewed(await productApi.gradeAssignment(reviewed.id, score, feedback, revision, reviewed.submission_revision));
      changed();
      await refresh("notifications");
    } catch (reason) {
      if (reason instanceof ApiError && reason.status === 409) {
        setStale(true);
        setError(new Error("Ответ ученика изменён. Перечитайте его перед проверкой."));
      } else {
        setError(reason);
      }
    } finally {
      setBusy(false);
    }
  }

  async function reread() {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const current = await productApi.assignment(reviewed.id);
      setReviewed(current);
      setScore(current.score ?? 0);
      setFeedback(current.feedback);
      setStale(false);
      changed();
      await refresh("notifications");
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(false);
    }
  }

  return <section className="form-stack">
    <h2>{heading}</h2>
    {error ? <LibraryError error={error} /> : null}
    {reviewed.answer ? <p className="material-prose">{reviewed.answer}</p> : !reviewed.submission_revision ? <p>Ученик ещё не отправил работу.</p> : null}
    <AssignmentFileLinks assignment={reviewed} purpose="submission" />
    {reviewed.status === "submitted" && !readOnly ? <form className="form-stack" onSubmit={event => { event.preventDefault(); void grade(false); }}>
      <label>Баллы<input type="number" required min={0} max={reviewed.max_score} disabled={busy} value={score} onChange={event => setScore(Number(event.target.value))} /></label>
      <label>Комментарий преподавателя<textarea maxLength={4000} disabled={busy} value={feedback} onChange={event => setFeedback(event.target.value)} /></label>
      <div className="actions">
        <button type="submit" disabled={busy || stale}>Принять</button>
        <button type="button" className="secondary" disabled={busy || stale} onClick={() => void grade(true)}>На исправление</button>
      </div>
    </form> : null}
    <div><button type="button" className="secondary" disabled={busy} onClick={() => void reread()}>Перечитать ответ</button></div>
  </section>;
}
