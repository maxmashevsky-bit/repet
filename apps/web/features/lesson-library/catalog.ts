type WorkshopLesson = {
  slug: string;
  title: string;
  description: string;
  file: string;
  topic: string;
  mark: string;
  section: string;
};

export const lessonCatalog: readonly WorkshopLesson[] = [];

export function findLesson(slug: string) {
  return lessonCatalog.find((lesson) => lesson.slug === slug);
}
