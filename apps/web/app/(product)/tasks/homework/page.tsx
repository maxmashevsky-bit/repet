import { Suspense } from "react";
import { HomeworkEditor } from "../../../../features/tasks/file-homework/HomeworkEditor";

export default function Page() {
  return <Suspense fallback={<p role="status">Загружаем редактор…</p>}><HomeworkEditor /></Suspense>;
}
