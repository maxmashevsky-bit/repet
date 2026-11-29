import { FamilyChildPage } from "../../../../features/family/FamilyChildPage";

export default async function Page({params, searchParams}: {
  params: Promise<{studentId: string}>;
  searchParams: Promise<{view?: string | string[]}>;
}) {
  const [{studentId}, {view}] = await Promise.all([params, searchParams]);
  const paymentView = view === "billing";
  return <FamilyChildPage key={`${studentId}:${paymentView}`} studentID={studentId} paymentView={paymentView}/>;
}
