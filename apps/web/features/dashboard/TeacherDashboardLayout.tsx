"use client";

import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Icon } from "../ui/Icon";
import styles from "./TeacherDashboard.module.css";

const sectionNames = {
  work: "Расписание и проверка",
  students: "Ученики",
  tools: "Инструменты преподавателя",
};

type SectionID = keyof typeof sectionNames;
type LayoutItem = { id: SectionID; visible: boolean };
const standardLayout: LayoutItem[] = [
  { id: "work", visible: true },
  { id: "students", visible: true },
  { id: "tools", visible: true },
];
const dragType = "application/x-repet-dashboard-section";

function readLayout(storageKey: string): LayoutItem[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "null");
    if (!Array.isArray(stored) || stored.length !== standardLayout.length) return standardLayout;
    if (!stored.every(item => item && Object.hasOwn(sectionNames, item.id) && typeof item.visible === "boolean")) return standardLayout;
    if (new Set(stored.map(item => item.id)).size !== stored.length) return standardLayout;
    return stored;
  } catch {
    return standardLayout;
  }
}

function revealInvitation(layout: LayoutItem[]) {
  return typeof window !== "undefined" && window.location.hash === "#invite-student"
    ? layout.map(item => item.id === "students" ? { ...item, visible: true } : item)
    : layout;
}

export function TeacherDashboardLayout({ userID, heading, actions, sections }: {
  userID: string;
  heading: ReactNode;
  actions: ReactNode;
  sections: Record<SectionID, ReactNode>;
}) {
  const storageKey = `repet:teacher-dashboard:v1:${userID}`;
  const [layout, setLayout] = useState(() => revealInvitation(readLayout(storageKey)));
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const handleHash = () => setLayout(revealInvitation);
    const handleStorage = (event: StorageEvent) => {
      if (event.key === storageKey || event.key === null) setLayout(revealInvitation(readLayout(storageKey)));
    };
    window.addEventListener("hashchange", handleHash);
    window.addEventListener("storage", handleStorage);
    return () => {
      window.removeEventListener("hashchange", handleHash);
      window.removeEventListener("storage", handleStorage);
    };
  }, [storageKey]);

  function apply(next: LayoutItem[]) {
    setLayout(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
      setNotice("");
    } catch {
      setNotice("Браузер не сохранил настройки. Изменения действуют до обновления страницы.");
    }
  }

  function move(id: string, destination: number) {
    const index = layout.findIndex(item => item.id === id);
    if (index < 0 || destination < 0 || destination >= layout.length || destination === index) return;
    const next = [...layout];
    const [item] = next.splice(index, 1);
    next.splice(destination, 0, item);
    apply(next);
  }

  return (
    <section className={`dashboard-page ${styles.dashboard}`}>
      <header className={styles.heading}>
        <div>{heading}</div>
        <div className={`actions ${styles.quickActions}`}>{actions}</div>
      </header>
      {layout.filter(item => item.visible).map(item => <Fragment key={item.id}>{sections[item.id]}</Fragment>)}
      <details className={styles.customize}>
        <summary>Настроить главную</summary>
        <div className={styles.customizePanel}>
          <p>Выберите блоки и их порядок в этом браузере.</p>
          <ol className={styles.settingsRows}>
            {layout.map((item, index) => (
              <li key={item.id}
                onDragOver={event => { if (event.dataTransfer.types.includes(dragType)) event.preventDefault(); }}
                onDrop={event => {
                  event.preventDefault();
                  move(event.dataTransfer.getData(dragType), index);
                }}>
                <span className={styles.grip} draggable aria-hidden="true" title="Перетащить блок" onDragStart={event => {
                  event.dataTransfer.effectAllowed = "move";
                  event.dataTransfer.setData(dragType, item.id);
                }}><Icon name="menu" size={16} /></span>
                <label>
                  <input type="checkbox" checked={item.visible} onChange={() => apply(layout.map(row => row.id === item.id ? { ...row, visible: !row.visible } : row))} />
                  {sectionNames[item.id]}
                </label>
                <button type="button" aria-label={`Выше — ${sectionNames[item.id]}`} disabled={index === 0} onClick={() => move(item.id, index - 1)}>↑</button>
                <button type="button" aria-label={`Ниже — ${sectionNames[item.id]}`} disabled={index === layout.length - 1} onClick={() => move(item.id, index + 1)}>↓</button>
              </li>
            ))}
          </ol>
          <button type="button" className={styles.listToggle} onClick={() => apply(standardLayout)}>Вернуть исходный вид</button>
          {notice && <p role="status">{notice}</p>}
        </div>
      </details>
    </section>
  );
}
