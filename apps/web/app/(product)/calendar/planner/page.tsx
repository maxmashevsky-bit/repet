import { TutorPlanner } from "../../../../features/tutor-planner/TutorPlanner";

export default async function Page({ searchParams }: { searchParams: Promise<{ relation?: string | string[] }> }) {
  const { relation } = await searchParams;
  const relationID = typeof relation === "string" ? relation : "";
  return <TutorPlanner key={relationID} relationID={relationID} />;
}
