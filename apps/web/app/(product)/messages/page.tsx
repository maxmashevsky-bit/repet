import { Suspense } from "react";
import "./messenger.css";
import { MessagesPage } from "../../../features/messages/MessagesPage";

export default function Page() {
  return <Suspense fallback={<div className="full-state">Загружаем сообщения...</div>}><MessagesPage /></Suspense>;
}
