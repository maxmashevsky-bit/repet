import type { Metadata } from "next";
import Image from "next/image";
import Link from "next/link";
import { CabinetPreview } from "../../features/tutor-landing/CabinetPreview";
import { lessonOffer, tutorProfile } from "../../features/tutor-landing/content";
import { TutorApplication, TutorApplicationButton } from "../../features/tutor-landing/TutorApplication";
import { Brand } from "../../features/ui/Brand";
import { Icon } from "../../features/ui/Icon";
import { PrivacyPolicyLink } from "../../features/ui/PrivacyPolicyLink";
import { dashboardPath } from "../../shared/lib/auth-navigation";
import styles from "./tutor-landing.module.css";

export const metadata: Metadata = {
  title: "Максим — репетитор по математике | Репет",
  description: "Онлайн-занятия по математике с Максимом. Школьная программа, подготовка к ОГЭ и ЕГЭ, индивидуальные уроки и набор в группы."
};

const goalArtwork = {
  school: <span className={styles.notebook} />,
  oge: <span className={styles.examPaper}><span className={styles.examCheck} /></span>,
  ege: <span className={styles.functionPlot}><span className={styles.plotCurve} /></span>
};

const goals: ReadonlyArray<{ title: string; detail: string; artwork: keyof typeof goalArtwork }> = [
  { title: "Школьная программа", detail: "Разберём темы, на которых стало сложно, и подготовимся к контрольным. Если нужно, вернёмся к основам и восполним пробелы.", artwork: "school" },
  { title: "Подготовка к ОГЭ", detail: "Потренируемся решать задания из экзамена, разберём типичные ошибки и научимся оформлять решения второй части.", artwork: "oge" },
  { title: "Подготовка к ЕГЭ", detail: "Выберем приоритеты под вашу цель, отработаем сложные задания и проверим готовность на пробных вариантах.", artwork: "ege" }
];

const trialTopics = ["Поймём, с чем нужна помощь", "Разберём несколько задач", "Наметим план занятий"];
const regularTopics = ["Объяснение темы и практика", "Задания и разбор ошибок в кабинете", "Обратная связь по учебным результатам"];

const questions = [
  { question: "С какого возраста можно заниматься?", answer: "Работаю с учениками любого возраста. Подбираю программу по уровню и задаче, будь то школьная тема, экзамен или возвращение к математике после перерыва." },
  { question: "Как проходит онлайн-урок?", answer: "Созваниваемся, вместе разбираем примеры, а затем ученик решает задачи сам и задаёт вопросы. Между занятиями расписание и задания доступны в кабинете «Репет»." },
  { question: "Что родитель сможет видеть в кабинете?", answer: "После подключения семейного доступа родитель видит расписание, задания и учебные результаты ребёнка." }
];

export default function TutorLandingPage() {
  const { name, bookingHref, telegramHref, reviews } = tutorProfile;

  const landing = (
    <div className={styles.landing}>
      <a className="skip-link" href="#about">Перейти к содержимому</a>
      <header className={`${styles.header} ${styles.wrap}`}>
        <Brand />
        <Link className={`button secondary ${styles.cabinet}`} href={dashboardPath}>
          Войти в кабинет <Icon name="arrow" size={18} />
        </Link>
      </header>

      <main id="about" className={styles.wrap}>
        <section className={styles.hero} aria-labelledby="tutor-title">
          <div className={styles.heroCopy}>
            <p className={styles.kicker}>{name} · Репетитор по математике</p>
            <h1 id="tutor-title">Математика, которую <em>понимают</em></h1>
            <p className={styles.intro}>Помогаю разобраться в школьных темах, увереннее решать задачи и готовиться к ОГЭ и ЕГЭ. Объясняю простыми словами и составляю план под цель каждого ученика.</p>
            <div className={styles.heroActions}>
              <TutorApplicationButton />
              <Link className={styles.textLink} href="#pricing">Стоимость занятий <Icon name="chevron" size={16} /></Link>
            </div>
          </div>
          <div className={styles.portrait}>
            <Image src="/tutor-portrait.webp" alt={`${name}, репетитор по математике`} width={960} height={1280} preload unoptimized />
            <span className={styles.experience}><strong>2+</strong><span>года преподаю</span></span>
          </div>
        </section>

        <section id="goals" className={styles.section} aria-labelledby="tutor-goals">
          <div className={styles.sectionHeading}>
            <h2 id="tutor-goals">С чем я помогаю</h2>
            <p>Работаю с учениками любого возраста. Отталкиваюсь от того, что уже получается и чего хочется достичь.</p>
          </div>
          <div className={styles.goals}>
            {goals.map(({ title, detail, artwork }) => (
              <article key={title} className={styles.goal}>
                <div className={styles.goalArtwork} aria-hidden="true">
                  {goalArtwork[artwork]}
                </div>
                <div className={styles.goalCopy}>
                  <h3>{title}</h3>
                  <p>{detail}</p>
                </div>
              </article>
            ))}
          </div>
        </section>

        <section id="formats" className={styles.section} aria-labelledby="tutor-formats">
          <div className={styles.sectionHeading}>
            <h2 id="tutor-formats">Форматы занятий</h2>
            <p>Встречаемся онлайн. Расписание и домашние задания доступны в личном кабинете.</p>
          </div>
          <div className={styles.formats}>
            <article>
              <Icon name="user" size={24} />
              <h3>Индивидуально</h3>
              <p>Занимаемся один на один. На уроке можно остановиться на сложной теме, задать сколько угодно вопросов и потренироваться в своём темпе.</p>
            </article>
            <article>
              <Icon name="chat" size={24} />
              <h3>В группе</h3>
              <p>Собираю группы по уровню и цели. На занятиях каждый решает задачи, а затем мы сравниваем подходы и вместе разбираем ошибки. Напишите мне во ВКонтакте, чтобы узнать, есть ли подходящая группа и когда она занимается.</p>
            </article>
          </div>
        </section>

        <section id="pricing" className={styles.section} aria-labelledby="tutor-pricing">
          <div className={styles.sectionHeading}>
            <h2 id="tutor-pricing">Сколько стоят занятия</h2>
            <p>Индивидуальные онлайн-уроки по {lessonOffer.durationMinutes} минут.</p>
          </div>
          <div className={styles.priceGrid}>
            <article className={`${styles.priceCard} ${styles.trialPrice}`}>
              <h3>Первое занятие</h3>
              <p className={styles.priceAmount}><strong>Бесплатно</strong></p>
              <ul className={styles.priceDetails}>
                {trialTopics.map((topic) => <li key={topic}><Icon name="check" size={19} />{topic}</li>)}
              </ul>
              <div className={styles.priceAction}><TutorApplicationButton>Записаться бесплатно</TutorApplicationButton></div>
            </article>
            <article className={styles.priceCard}>
              <h3>Следующие занятия</h3>
              <p className={styles.priceAmount}>
                <strong>{lessonOffer.regularPrice}</strong>
                <del aria-label={`Прежняя цена ${lessonOffer.previousPrice}`}>{lessonOffer.previousPrice}</del>
              </p>
              <ul className={styles.priceDetails}>
                {regularTopics.map((topic) => <li key={topic}><Icon name="check" size={19} />{topic}</li>)}
              </ul>
              <div className={styles.priceAction}>
                <a className="button secondary" href={bookingHref}>Договориться о занятиях во ВКонтакте <Icon name="arrow" size={18} /></a>
              </div>
            </article>
          </div>
        </section>

        <section id="cabinet-preview" className={styles.section} aria-labelledby="tutor-cabinet-preview">
          <div className={styles.sectionHeading}>
            <h2 id="tutor-cabinet-preview">Личный кабинет ученика и родителя</h2>
            <p>Ученик видит свои уроки, задания и переписку. После подключения семейного доступа родителю доступны расписание и учебные результаты.</p>
          </div>
          <CabinetPreview />
        </section>

        <section className={`${styles.section} ${styles.reviews}`} aria-labelledby="tutor-reviews">
          <div className={styles.sectionHeading}>
            <h2 id="tutor-reviews">Отзывы учеников</h2>
            <p>Мне пишут ученики, которые готовились со мной к ОГЭ и ЕГЭ. Отзывы о подготовке могу показать при знакомстве.</p>
          </div>
          {reviews.length > 0 && (
            <div className={styles.reviewList}>
              {reviews.map(({ quote, author, goal }) => (
                <figure key={`${author}:${quote}`}>
                  <blockquote><p>{quote}</p></blockquote>
                  <figcaption><strong>{author}</strong><span>{goal}</span></figcaption>
                </figure>
              ))}
            </div>
          )}
        </section>

        <section className={`${styles.section} ${styles.faq}`} aria-labelledby="tutor-questions">
          <h2 id="tutor-questions">Частые вопросы</h2>
          <div>
            {questions.map(({ question, answer }) => (
              <details key={question}>
                <summary>{question}<Icon name="chevron" size={18} /></summary>
                <p>{answer}</p>
              </details>
            ))}
          </div>
        </section>

      </main>

      <footer className={`${styles.footer} ${styles.wrap}`}>
        <Brand />
        <nav className={styles.footerContacts} aria-label="Связаться с преподавателем">
          <a href={bookingHref}><Icon name="chat" size={16} /> ВКонтакте</a>
          <a href={telegramHref}><Icon name="send" size={16} /> Telegram</a>
        </nav>
        <div className={styles.footerLegal}>
          <PrivacyPolicyLink>Конфиденциальность</PrivacyPolicyLink>
          <Link href="/terms">Условия использования</Link>
        </div>
      </footer>
    </div>
  );

  return <TutorApplication bookingHref={bookingHref}>{landing}</TutorApplication>;
}
