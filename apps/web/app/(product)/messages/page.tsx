import { Suspense } from "react";
import "./messenger.css";
import { MessagesPage } from "../../../features/messages/MessagesPage";

export const dynamic = "force-dynamic";

export default function Page() {
  return <Suspense fallback={<div className="full-state">Загружаем сообщения...</div>}><MessagesPage pageRead={process.env.REPET_MESSAGES_BFF !== "0"} /></Suspense>;
}
