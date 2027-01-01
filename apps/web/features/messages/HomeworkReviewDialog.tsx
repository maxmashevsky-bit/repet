"use client";

import { useEffect, useRef } from "react";
import Link from "next/link";
import { FileHomeworkPage } from "../tasks/file-homework/FileHomeworkPage";
import { Icon } from "../ui/Icon";

export function HomeworkReviewDialog({ assignment, attempt, close, onChanged }: {
  assignment: string;
  attempt?: number;
  close: () => void;
  onChanged: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => { if (element?.open) element.close(); };
  }, []);
  const href = `/tasks/${assignment}${attempt ? `?attempt=${attempt}` : ""}`;
  return <dialog ref={dialog} className="chat-homework-dialog" aria-label="Проверка задания"
    onCancel={event => { event.preventDefault(); close(); }}>
    <header>
      <Link href={href}>Открыть на странице задания</Link>
      <button type="button" className="messenger-icon" aria-label="Закрыть проверку" onClick={close}><Icon name="close"/></button>
    </header>
    <FileHomeworkPage assignmentID={assignment} attempt={attempt} embedded onChanged={onChanged} />
  </dialog>;
}
