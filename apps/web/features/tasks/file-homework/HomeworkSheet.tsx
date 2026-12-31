"use client";

import { useEffect, useState } from "react";
import type { HomeworkDocument, HomeworkFile } from "../../../shared/api/file-homework";
import styles from "./Homework.module.css";

export function HomeworkSheet({ document, file, url, local }: {
  document: HomeworkDocument; file?: HomeworkFile; url?: string; local?: File;
}) {
  const [preview, setPreview] = useState<{ url: string; pages: number; page: number }>();
  const [failed, setFailed] = useState(false);
  const [page, setPage] = useState(0);
  const [retry, setRetry] = useState(0);
  const isImage = local ? /\.(png|jpe?g)$/i.test(local.name) : file?.content_type.startsWith("image/");
  const active = isImage || page > 0;
  useEffect(() => {
    if (!active || (!url && !local) || (local && !isImage)) return;
    const controller = new AbortController();
    let objectURL = "";
    async function load() {
      let blob: Blob;
      let pages = 0;
      if (local) blob = local;
      else {
        const path = isImage ? url! : url! + "?page=" + page;
        const res = await fetch(path, { credentials: "include", cache: "no-store", signal: controller.signal });
        if (!res.ok) throw new Error();
        if (!isImage) pages = Number(res.headers.get("X-PDF-Pages"));
        blob = await res.blob();
      }
      if (controller.signal.aborted) return;
      objectURL = URL.createObjectURL(blob);
      setPreview({ url: objectURL, pages, page });
      setFailed(false);
    }
    void load().catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => { controller.abort(); if (objectURL) URL.revokeObjectURL(objectURL); };
  }, [active, isImage, local, page, retry, url]);
  const ready = preview?.page === page && !failed;
  function show(next: number) {
    setFailed(false);
    setPage(next);
  }
  return <section className={`panel ${styles.stack}`}>
    <h2>Лист заданий</h2>
    {local || file ? <div className={styles.stack}>
      <div className={styles.inline}>
        <strong>{local?.name ?? file?.name}</strong>
        {url && !local ? <a className="button secondary" href={url}>Скачать файл</a> : null}
        {url && !local && !isImage && !page ? <button className="secondary" type="button" onClick={() => show(1)}>Показать PDF</button> : null}
      </div>
      {local && !isImage ? <p className="muted">Предпросмотр PDF появится после сохранения файла.</p> : null}
      {active ? ready
        // The authorized, normalized page is displayed from a private object URL.
        // eslint-disable-next-line @next/next/no-img-element
        ? <img className={styles.previewImage} src={preview.url} alt={isImage ? "Условия заданий" : `Страница ${page} PDF с условиями`} />
        : failed ? <div className={styles.inline}><p role="alert">Предпросмотр недоступен.</p>
          <button type="button" className="secondary" onClick={() => { setFailed(false); setRetry(value => value + 1); }}>Повторить</button>
        </div> : <p role="status">Загружаем лист…</p> : null}
      {!isImage && page > 0 && preview?.pages ? <div className={styles.inline}>
        <button type="button" className="secondary" disabled={page === 1} onClick={() => show(page - 1)}>Предыдущая</button>
        <span>Страница {page} из {preview.pages}</span>
        <button type="button" className="secondary" disabled={page >= preview.pages} onClick={() => show(page + 1)}>Следующая</button>
      </div> : null}
    </div> : null}
    <ol className={styles.list} start={document.first}>
      {document.questions.map((q, i) => q.prompt.trim() ? <li className={styles.row} key={q.id}>
        <p><strong>№{document.first + i}.</strong> {q.prompt}</p>
      </li> : null)}
    </ol>
    {!file && !local && !document.questions.some(q => q.prompt.trim()) ? <p className="muted">Добавьте файл с условиями или заполните условия номеров.</p> : null}
  </section>;
}
