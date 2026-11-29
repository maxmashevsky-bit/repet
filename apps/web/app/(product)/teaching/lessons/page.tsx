import Link from "next/link";
import { Icon } from "../../../../features/ui/Icon";

export default function LessonsPage() {
  return (
    <section className="lesson-library">
      <Link className="inline-link arrow-link" href="/dashboard"><Icon name="arrow" className="back" size={16} />К кабинету</Link>
      <header className="library-heading">
        <div><p className="library-eyebrow">Кабинет преподавателя</p><h1>Мастерская уроков</h1><p className="muted">Математика: от первого наблюдения до самостоятельного решения.</p></div>
      </header>
      <p className="notice">В мастерской пока нет уроков.</p>
    </section>
  );
}
