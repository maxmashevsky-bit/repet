"use client";

import Image from "next/image";
import { useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from "react";
import type { Exercise } from "../../shared/api/catalog";
import type { ExerciseAnswer, ExerciseAttempt } from "../../shared/api/exercises";
import { Icon } from "../ui/Icon";
import { ApiError } from "../../shared/api/client";
import { type AnswerDraftContext } from "../../shared/lib/answer-drafts";
import { useAnswerDraft } from "../../shared/lib/use-answer-draft";
import { parseAnswer, parseExercise, answerError } from "./schema";
import { exerciseRegistry } from "./registry";

export type SubmitExercise = (exercise: Exercise, answer: ExerciseAnswer, requestID: string) => Promise<ExerciseAttempt>;
type Props = { exercise: unknown; submit?: SubmitExercise; initialAttempt?: ExerciseAttempt; draftContext?: AnswerDraftContext; index?: number;onDirtyChange?:(dirty:boolean)=>void;submitLabel?:string;disabled?:boolean };
type ResultFocus = { origin: Element | null };

export function ExerciseRenderer(props: Props) {
  const resultRef = useRef<HTMLParagraphElement>(null);
  const [resultFocus, requestResultFocus] = useState<ResultFocus>();
  // Saving an attempt can remount the session. Focus the result after the new session is rendered.
  useLayoutEffect(() => {
    if (resultFocus && (document.activeElement === resultFocus.origin || document.activeElement === document.body)) {
      resultRef.current?.focus();
    }
  }, [resultFocus]);

  let exercise: Exercise;
  try { exercise = parseExercise(props.exercise); } catch { return <p className="engine-error" role="alert">Упражнение имеет неподдерживаемый формат.</p>; }
  if (props.initialAttempt && answerError(exercise, props.initialAttempt.answer)) return <p className="engine-error" role="alert">Сохранённый ответ не соответствует заданию.</p>;
  const context = props.draftContext;
  return <ExerciseSession key={JSON.stringify([context?.userID,context?.runID,context?.versionID,exercise.id,props.initialAttempt?.id,props.initialAttempt?.status])} {...props} exercise={exercise} resultRef={resultRef} requestResultFocus={requestResultFocus} />;
}

function ExerciseSession({ exercise, submit, initialAttempt, draftContext, index,onDirtyChange,submitLabel,disabled=false,resultRef,requestResultFocus }: Omit<Props, "exercise"> & {
  exercise: Exercise;
  resultRef: RefObject<HTMLParagraphElement | null>;
  requestResultFocus: (focus: ResultFocus) => void;
}) {
  const entry = exerciseRegistry[exercise.kind];
  const Input = entry.Component;
  const [accepted, setAccepted] = useState<ExerciseAnswer>(initialAttempt?.answer ?? entry.initial(exercise));
  const draft = useAnswerDraft(submit && draftContext ? { ...draftContext, exerciseID: exercise.id, baseAttemptID: initialAttempt?.id ?? null } : null, accepted);
  const { answer, dirty } = draft;
  const [status, setState] = useState<"idle" | "checking" | "correct" | "incorrect" | "needs_review" | "submitted">(initialAttempt?.status ?? "idle");
  const state = dirty && status !== "checking" ? "idle" : status;
  const [feedback, setFeedback] = useState(initialAttempt?.feedback ?? "");
  const [error, setError] = useState("");
  const checking = useRef(false);
  const errorID = useId();
  const titleID = useId();
  useEffect(() => { onDirtyChange?.(dirty); }, [dirty,onDirtyChange]);
  function change(value: ExerciseAnswer) {
    if(disabled || !draft.ready || checking.current)return;
    draft.change(value); setState("idle"); setFeedback(""); setError("");
  }
  const canCheck = Boolean(submit && draft.ready && !disabled && state === "idle");
  async function check() {
    if (!submit || checking.current || !canCheck) return;
    const invalid = answerError(exercise, answer);
    if (invalid) { setError(invalid); return; }
    const origin = document.activeElement;
    checking.current = true; setState("checking"); setError("");
    try {
      const requestID = draft.prepare();
      const result = await submit(exercise, parseAnswer(exercise, answer), requestID);
      draft.confirm(requestID);
      setAccepted(result.answer); setState(result.status); setFeedback(result.feedback);
      requestResultFocus({ origin });
    } catch (error) {
      setState("idle");
      setError(error instanceof ApiError && error.status === 409 ? "Версия урока изменилась. Обновите страницу перед отправкой." : error instanceof ApiError && error.status === 401 ? "Сессия истекла. Войдите заново." : "Не удалось отправить ответ. Повторите попытку.");
    } finally { checking.current = false; }
  }
  const messages = { idle: "", checking: "Проверяется…", correct: "Верно", incorrect: "Неверно", needs_review: "Требует проверки преподавателем",submitted:"Ответ сохранён" };
  return <section className={`engine-exercise engine-${state}`} aria-labelledby={titleID} data-exercise-kind={exercise.kind} onKeyDown={(event) => { if (event.key === "Enter" && event.target instanceof HTMLInputElement && event.target.type === "text") { event.preventDefault(); void check(); } }}>
    <div className="material-exercise-caption"><h3 id={titleID}>{index !== undefined ? `Упражнение ${index + 1}` : "Упражнение"}</h3><span>{entry.label}</span></div>
    <p className="engine-prompt">{exercise.prompt}</p>
    {exercise.media?.map(media=><figure className="exercise-media" key={media.asset_id}><Image unoptimized width={600} height={420} style={{width:"auto",height:"auto"}} src={`/api/v1/pdf-assets/${encodeURIComponent(media.asset_id)}`} alt={media.alt} loading="lazy" /><figcaption>{media.alt}</figcaption></figure>)}
    <Input exercise={exercise} value={answer} onChange={change} disabled={disabled || !submit || !draft.ready || state === "checking"} errorID={errorID} invalid={Boolean(error)} />
    {error ? <p className="engine-error" id={errorID} role="alert">{error}</p> : null}
    {draft.warning ? <p className="engine-error">{draft.warning}</p> : null}
    {submit || state !== "idle" ? <div className="engine-actions">{submit ? <button type="button" disabled={!canCheck} onClick={() => void check()}>{state === "checking" ? "Проверяется…" : submitLabel??(exercise.kind === "long_text" ? "Отправить преподавателю" : "Проверить ответ")}<Icon name={exercise.kind === "long_text" ? "send" : "check"} size={17} /></button> : null}<p ref={resultRef} tabIndex={-1} className="engine-status" role="status" aria-live="polite">{messages[state]}</p></div> : null}
    {!dirty && feedback ? <div className="engine-feedback"><strong>Комментарий преподавателя</strong><p>{feedback}</p></div> : null}
  </section>;
}
