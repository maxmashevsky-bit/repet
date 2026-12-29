import { FamilyChildPage } from "../../../../features/family/FamilyChildPage";

export default async function Page({params, searchParams}: {
  params: Promise<{studentId: string}>;
  searchParams: Promise<{view?: string | string[]; assignment?: string | string[]; lesson?: string | string[]}>;
}) {
  const [{studentId}, {view, assignment, lesson}] = await Promise.all([params, searchParams]);
  const initialView = view === "billing" || view === "assignments" || view === "lessons" || view === "exams" || view === "notes" ? view : "overview";
  const requestedID = initialView === "assignments" ? assignment : initialView === "lessons" ? lesson : undefined;
  const focusID = typeof requestedID === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(requestedID)
    ? requestedID : undefined;
  return <FamilyChildPage key={`${studentId}:${initialView}:${focusID ?? ""}`} studentID={studentId} initialView={initialView} focusID={focusID}/>;
}
