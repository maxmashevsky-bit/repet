"use client";

import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Icon, type IconName } from "../ui/Icon";
import styles from "./tutor-cabinet-preview.module.css";

const sections: ReadonlyArray<{ id: string; title: string; detail: string; icon: IconName; heading: string; sample: ReactNode }> = [
  {
    id: "calendar",
    title: "Расписание занятий",
    detail: "Ближайшие уроки и прошедшие встречи в календаре.",
    icon: "calendar",
    heading: "Календарь",
    sample: <ul className={styles.demoList}>
      <li><span className={styles.day}>Вт</span><div><strong>Дроби и смешанные числа</strong><span>Вторник · 16:30–17:15</span></div></li>
      <li><span className={styles.day}>Чт</span><div><strong>Задачи на дроби</strong><span>Четверг · 16:30–17:15</span></div></li>
    </ul>,
  },
  {
    id: "progress",
    title: "Учебные результаты",
    detail: "Что уже получается и над чем ещё стоит поработать.",
    icon: "chart",
    heading: "Успеваемость",
    sample: <div className={styles.progress}>
      <strong>Сложение дробей</strong>
      <div className={styles.progressScore}><span>Решено верно</span><strong>4 из 5 задач</strong></div>
      <progress max={5} value={4} aria-label="Решено верно" />
      <p>Следующий шаг — сложение дробей с разными знаменателями.</p>
    </div>,
  },
  {
    id: "tasks",
    title: "Задания и разборы",
    detail: "Можно вернуться к заданиям, ответам и комментариям.",
    icon: "task",
    heading: "Задания",
    sample: <ul className={styles.demoList}>
      <li><span className={styles.day}><Icon name="check" size={19} /></span><div><strong>Приведение к общему знаменателю</strong><span>Проверено · есть комментарий</span></div></li>
      <li><span className={styles.day}><Icon name="task" size={19} /></span><div><strong>Сложение и вычитание дробей</strong><span>Практика к следующему уроку</span></div></li>
    </ul>,
  },
  {
    id: "messages",
    title: "Переписка с репетитором",
    detail: "Можно задать вопрос или прислать фото решения.",
    icon: "chat",
    heading: "Сообщения",
    sample: <div className={styles.messages}>
      <p>Я решил вторую задачу, можешь посмотреть?</p>
      <p><Icon name="attach" size={17} /> Решение задачи.jpg</p>
      <p>Посмотрю. На следующем уроке разберём, как проверить ответ.</p>
    </div>,
  },
];

export function CabinetPreview() {
  const prefix = useId();
  const [selected, setSelected] = useState(0);
  const tabs = useRef<Array<HTMLButtonElement | null>>([]);

  function handleTabKey(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    let next: number;
    switch (event.key) {
      case "ArrowUp":
      case "ArrowLeft": next = (index + sections.length - 1) % sections.length; break;
      case "ArrowDown":
      case "ArrowRight": next = (index + 1) % sections.length; break;
      case "Home": next = 0; break;
      case "End": next = sections.length - 1; break;
      default: return;
    }
    event.preventDefault();
    setSelected(next);
    tabs.current[next]?.focus();
  }

  return (
    <div className={styles.layout}>
      <div className={styles.tabs} role="tablist" aria-label="Разделы кабинета">
        {sections.map(({ id, title, detail, icon }, index) => (
          <button
            key={id}
            ref={(node) => { tabs.current[index] = node; }}
            id={`${prefix}-tab-${id}`}
            className={styles.tab}
            type="button"
            role="tab"
            aria-label={title}
            aria-describedby={`${prefix}-detail-${id}`}
            aria-controls={`${prefix}-panel-${id}`}
            aria-selected={index === selected}
            tabIndex={index === selected ? 0 : -1}
            onClick={() => setSelected(index)}
            onKeyDown={(event) => handleTabKey(event, index)}
          >
            <Icon name={icon} size={19} />
            <span><strong>{title}</strong><span id={`${prefix}-detail-${id}`} className={styles.detail}>{detail}</span></span>
            <Icon name="chevron" size={17} className={styles.arrow} />
          </button>
        ))}
      </div>

      <div className={styles.preview}>
        {sections.map(({ id, icon, heading, sample }, index) => (
          <div
            key={id}
            id={`${prefix}-panel-${id}`}
            className={styles.panel}
            role="tabpanel"
            aria-labelledby={`${prefix}-tab-${id}`}
            tabIndex={0}
            hidden={index !== selected}
          >
            <div className={styles.window}>
              <span className={styles.caption}>Пример кабинета</span>
              <h3><Icon name={icon} size={21} />{heading}</h3>
              {sample}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
