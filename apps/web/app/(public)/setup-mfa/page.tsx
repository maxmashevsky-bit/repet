import { Suspense } from "react";
import { MFASetupPage } from "../../../features/auth/MFASetupPage";

export default function Page() {
  return <Suspense><MFASetupPage /></Suspense>;
}
