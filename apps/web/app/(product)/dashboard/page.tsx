import { DashboardPage } from "../../../features/dashboard/DashboardPage";
import { TutorApplicationsDashboardInbox } from "../../../features/dashboard/TutorApplicationsInbox";

export default function HomePage() {
  return (
    <div className="dashboard-page">
      <DashboardPage />
      <TutorApplicationsDashboardInbox />
    </div>
  );
}
