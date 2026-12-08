"use client";

import { useEffect, useState } from "react";
import type { CatalogPage, Exercise } from "../../shared/api/catalog";
import { exerciseApi, type ExerciseAttempt } from "../../shared/api/exercises";
import { LibraryError, LibraryLoading } from "../material-library/LibraryUI";
import { Icon } from "../ui/Icon";
import { ExerciseRenderer } from "./ExerciseRenderer";
import { parseAttempt, parseAttemptsPage } from "./schema";

const pageSize = 20;

export function LessonExercises({ lessonID, exercises, author }: { lessonID: string; exercises: Exercise[]; author: boolean }) {
  return <section className="material-exercises">
    <div className="material-results-heading"><h2>Упражнения <span>{exercises.length}</span></h2></div>
    {exercises.map((exercise, index) => <ExerciseRenderer key={exercise.id} exercise={exercise} index={index} />)}
    {author ? <SolutionReviews lessonID={lessonID} /> : null}
  </section>;
}

function SolutionReviews({ lessonID }: { lessonID: string }) {
  const [page, setPage] = useState(0);
  const [retry, setRetry] = useState(0);
  const key = `${lessonID}:${page}:${retry}`;
  const [state, setState] = useState<{ key: string; data?: Pick<CatalogPage<ExerciseAttempt>, "items" | "total">; error?: unknown }>({ key: "" });
  useEffect(() => {
    const controller = new AbortController();
    exerciseApi.writtenAttempts(lessonID, page * pageSize, pageSize, controller.signal)
      .then(parseAttemptsPage)
      .then(data => { if (!controller.signal.aborted) setState({ key, data }); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setState({ key, error }); });
    return () => controller.abort();
  }, [lessonID, key, page]);

  function reviewed(updated: ExerciseAttempt) {
    setState(current => current.key === key && current.data
      ? { key, data: { ...current.data, items: current.data.items.map(item => item.id === updated.id ? updated : item) } }
      : current);
  }

  const loading = state.key !== key;
  const data = loading ? undefined : state.data;
  return <section className="engine-reviews" aria-busy={loading}>
    <h2>Решения учеников</h2>
    <button type="button" className="secondary" disabled={loading} onClick={() => { setPage(0); setRetry(value => value + 1); }}>
      <Icon name="arrow" size={16} />Обновить решения
    </button>
    {loading ? <LibraryLoading /> : state.error ? <LibraryError error={state.error} retry={() => setRetry(value => value + 1)} /> :
      data?.items.length ? data.items.map(attempt => <ReviewSolution key={`${attempt.id}:${attempt.status}`} lessonID={lessonID} attempt={attempt} reviewed={reviewed} />) :
      <p className="muted">Решений на проверку пока нет на этой странице.</p>}
    {data && (page > 0 || data.total > pageSize) ? <nav className="material-pagination" aria-label="Страницы решений">
      <button className="secondary" type="button" disabled={page === 0} onClick={() => setPage(page - 1)}>Назад</button>
      <span>{page + 1} / {Math.max(page + 1, Math.ceil(data.total / pageSize))}</span>
      <button className="secondary" type="button" disabled={(page + 1) * pageSize >= data.total || (page + 1) * pageSize > 100000} onClick={() => setPage(page + 1)}>Далее</button>
    </nav> : null}
  </section>;
}

function ReviewSolution({ lessonID, attempt, reviewed }: { lessonID: string; attempt: ExerciseAttempt; reviewed: (attempt: ExerciseAttempt) => void }) {
  const [verdict, setVerdict] = useState<"correct" | "incorrect">("correct");
  const [feedback, setFeedback] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  async function save() {
    if (busy) return;
    setBusy(true); setError(null);
    try { reviewed(parseAttempt(await exerciseApi.review(lessonID, attempt.id, verdict, feedback))); } catch (error) { setError(error); } finally { setBusy(false); }
  }
  if (attempt.status === "submitted") return <article className="engine-review"><h3>{attempt.student_name}</h3><p>{attempt.prompt}</p><p className="engine-written-solution">{attempt.answer.value}</p><p className="muted">Ожидает завершения контрольной</p></article>;
  return <article className="engine-review"><div className="material-exercise-caption"><h3>{attempt.student_name}</h3><span>Версия {attempt.version}</span></div><p>{attempt.prompt}</p><p className="engine-written-solution">{attempt.answer.value}</p>{attempt.status === "needs_review" ? <><fieldset disabled={busy} className="engine-verdict"><legend>Результат проверки</legend><label><input type="radio" name={`review-${attempt.id}`} checked={verdict === "correct"} onChange={() => setVerdict("correct")} />Верно</label><label><input type="radio" name={`review-${attempt.id}`} checked={verdict === "incorrect"} onChange={() => setVerdict("incorrect")} />Неверно</label></fieldset><label>Комментарий<textarea aria-label={`Комментарий для ${attempt.student_name}`} rows={3} maxLength={10000} value={feedback} onChange={(event) => setFeedback(event.target.value)} disabled={busy} /></label>{error ? <LibraryError error={error} /> : null}<button type="button" disabled={busy} onClick={() => void save()}><Icon name="check" size={17} />{busy ? "Сохраняем…" : "Сохранить проверку"}</button></> : <div className="engine-feedback"><strong>{attempt.status === "correct" ? "Верно" : "Неверно"}</strong>{attempt.feedback ? <p>{attempt.feedback}</p> : null}</div>}</article>;
}
