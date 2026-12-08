"use client";

import { useId, useState } from "react";
import type { Assignment } from "../../shared/api/types";
import { Icon } from "../ui/Icon";

const fileLimit = 5;
const byteLimit = 5 * 1024 * 1024;
const accept = ".jpg,.jpeg,.png,.pdf,image/jpeg,image/png,application/pdf";

export function AssignmentFilePicker({ files, change, disabled, replacement }: {
  files: File[];
  change: (files: File[]) => void;
  disabled?: boolean;
  replacement?: boolean;
}) {
  const hintID = useId();
  const [error, setError] = useState("");

  function add(selected: FileList | null) {
    if (!selected?.length) return;
    const next = [...files, ...Array.from(selected)];
    if (next.some(file => !/\.(jpe?g|png|pdf)$/i.test(file.name.trim()) || !file.size)) {
      setError("Выберите фото JPG, PNG или PDF.");
      return;
    }
    if (next.length > fileLimit || next.reduce((total, file) => total + file.size, 0) > byteLimit) {
      setError("Можно прикрепить до 5 файлов общим размером до 5 МиБ.");
      return;
    }
    setError("");
    change(next);
  }

  return <div className="form-stack">
    <label>Прикрепить фото или PDF
      <input type="file" accept={accept} multiple disabled={disabled} aria-describedby={hintID} onChange={event => {
        add(event.currentTarget.files);
        event.currentTarget.value = "";
      }} />
    </label>
    <small id={hintID} className="muted">JPG, PNG или PDF · до 5 файлов и 5 МиБ суммарно.{replacement ? " Новые файлы заменят вложения предыдущего ответа." : ""}</small>
    {error ? <p className="field-error" role="alert">{error}</p> : null}
    {files.length ? <ul className="form-stack">{files.map((file, index) => <li key={`${file.name}:${file.lastModified}:${index}`}>
      <span>{file.name}</span>{" "}
      <button className="secondary" type="button" disabled={disabled} aria-label={`Убрать ${file.name}`} onClick={() => {
        setError("");
        change(files.filter((_, i) => i !== index));
      }}>Убрать</button>
    </li>)}</ul> : null}
  </div>;
}

export function AssignmentFileLinks({ assignment, purpose }: { assignment: Assignment; purpose: "condition" | "submission" }) {
  const files = assignment.files?.filter(file => file.purpose === purpose);
  if (!files?.length) return null;
  return <ul className="form-stack" aria-label={purpose === "condition" ? "Файлы задания" : "Файлы ответа"}>
    {files.map(file => <li key={file.id}><a className="inline-link" download={file.filename}
      href={`/api/v1/assignments/${encodeURIComponent(assignment.id)}/files/${encodeURIComponent(file.id)}`}>
      <Icon name="attach" size={16} />{file.filename}
    </a></li>)}
  </ul>;
}
