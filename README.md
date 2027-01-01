# ![Репет — кабинет для занятий с репетитором](docs/images/repet-cover.svg)

<p align="center">
  <a href="#быстрый-старт"><strong>Быстрый старт</strong></a>&emsp;
  <a href="#возможности">Возможности</a>&emsp;
  <a href="#архитектура">Архитектура</a>&emsp;
  <a href="#проверки">Проверки</a>
</p>

В **Репете** преподаватель планирует занятия и отправляет задания в чат. Ученик открывает работу из переписки, сдаёт решение и получает разбор. С согласия ребёнка родитель видит прогресс и оплату в своём кабинете.

<details>
<summary><strong>Пример из чата · Доработка № 13</strong></summary>

У ученицы 8 из 10 за тестовую часть. В письменной части преподаватель просит исправить только № 13. Ученица проверяет знак, отправляет исправление и получает отчёт. Баллы за тестовую часть сохраняются.

![Чат преподавателя с ученицей. Карточки ведут к первой сдаче, доработке, исправленному решению и отчёту. Справа виден статус задания.](docs/images/repet-messages.png)

[Ответы с телефона](docs/release-audit/03-student-mobile.png) · [Проверка работы](docs/release-audit/05-teacher-review.png) · [Доработка № 13](docs/release-audit/05-a-correction.png) · [Сводка для родителя](docs/release-audit/07-family-mobile.png)

*Снимки сделаны на локальном стенде с тестовыми данными.*

</details>

## Быстрый старт

Понадобятся **Git**, **Docker с BuildKit** и **Docker Compose V2** с поддержкой флага `--wait`. Compose установит зависимости и подготовит PostgreSQL.

```sh
git clone --branch codex/repet-messenger https://github.com/maxmashevsky-bit/repet.git
cd repet
docker compose up --build -d --wait
```

Если ветка уже открыта, выполните только последнюю команду из корня репозитория.

| Что открыть | Что должно появиться |
| --- | --- |
| [Кабинет](http://127.0.0.1:3000/login) | Форма входа и переход к регистрации |
| [Mailpit](http://127.0.0.1:8025) | Локальный почтовый ящик для всех тестовых адресов |
| [Готовность API](http://127.0.0.1:8080/readyz) | HTTP 200 после подключения к PostgreSQL |

Compose создаёт роли PostgreSQL, применяет миграции и запускает API с правами приложения. Для `db-setup` и `db-migrate` состояние `Exited (0)` означает успех. Используйте вымышленные данные. Письма остаются в Mailpit.

### Первое занятие

<details>
<summary><strong>Создать два аккаунта и проверить сдачу задания</strong></summary>

Откройте два профиля браузера. Все ссылки из писем открывайте в профиле соответствующего получателя.

1. **Создайте приглашение преподавателя** в терминале из корня проекта.

   ```sh
   docker compose exec -T api /app/api -issue-tutor-invite teacher@example.test
   ```

   Откройте полученную ссылку в первом профиле. Зарегистрируйтесь с адресом `teacher@example.test`, подтвердите почту через [Mailpit](http://127.0.0.1:8025), вернитесь к приглашению и нажмите **Принять приглашение**. Ссылка личная, храните её в секрете.

2. **Подключите ученика.** В кабинете преподавателя выберите **Главное → Пригласить ученика**, укажите `student@example.test` и нажмите **Создать приглашение**. Скопируйте «Ссылку для ученика» во второй профиль. Зарегистрируйтесь с этим адресом, подтвердите почту и примите приглашение.
3. **Назначьте работу.** Запланируйте занятие в **Календаре**. В кабинете преподавателя выберите **Задания → Работа из файла → Только письменные решения**. Приложите лист с задачами в PDF, PNG или JPEG. Укажите название, ученика и будущий срок сдачи, затем нажмите **Выдать задание**.
4. **Отправьте задание в чат.** В **Сообщениях** выберите ученика, нажмите на скрепку, выберите **Задание** и отправьте карточку работы. В профиле ученика нажмите **Посмотреть задание → Перейти к заданию**, приложите решение и отправьте преподавателю.
5. **Проверьте результат.** В чате преподавателя нажмите **Открыть сдачу**, заполните поле «Мой отчёт» и отправьте отчёт. Вернитесь в профиль ученика и проверьте, что комментарий появился в работе.

</details>

<details>
<summary><strong>Если что-то не открывается</strong></summary>

```sh
docker compose ps -a
docker compose logs --tail=100 db-setup db-migrate api web pdf-extractor
```

- **Порт занят.** Задайте свободные порты в локальном `.env` через `WEB_PORT`, `API_PORT`, `HTML_PREVIEW_PORT`, `POSTGRES_PORT`, `MAILPIT_PORT` и `SMTP_PORT`. Затем повторите сборку.
- **После подтверждения снова нужен вход.** Используйте один профиль и один адрес. Для браузера `localhost` и `127.0.0.1` — разные хосты. Если задан `APP_PUBLIC_URL`, он должен совпадать с адресом веба, включая порт.
- **Вместо кабинета преподавателя открылся ученический.** Обычная регистрация создаёт ученика. Откройте исходную ссылку преподавателя под подтверждённым адресом и примите приглашение.
- **Список диалогов пуст.** Проверьте, принял ли ученик приглашение. Карточка в планировщике сама по себе не связывает аккаунты.
- **Не открывается HTML-урок.** Открывайте урок из кабинета. Для изолированного просмотра браузеру нужен доступ к `http://html.localhost:8081`. При смене порта пересоберите веб.

</details>

Для остановки выполните `docker compose down`. База и приватные файлы сохранятся в именованных томах. **Флаг `-v` удаляет эти данные.**

## Возможности

| Раздел | Что можно сделать |
| :---: | --- |
| <img src="docs/images/home.svg" width="36" height="36" alt=""><br>**Главное** | Открыть ближайшие занятия, пригласить ученика и перейти к [планировщику](docs/TUTOR_PLANNER.md) со ставками и типовой неделей. |
| <img src="docs/images/chat.svg" width="36" height="36" alt=""><br>**Сообщения** | Найти фразу в истории, ответить цитатой, прикрепить файл, урок или задание. При переключении диалогов черновики сохраняются до перезагрузки страницы. [Как устроена переписка](docs/MESSAGING.md) |
| <img src="docs/images/calendar.svg" width="36" height="36" alt=""><br>**Календарь** | Согласовать время, перенести занятие и отметить его проведение. Расписание видно связанным аккаунтам. |
| <img src="docs/images/tasks.svg" width="36" height="36" alt=""><br>**Задания** | Назначить [упражнение](docs/LEARNING_ASSIGNMENTS.md), принять фото или PDF, вернуть на доработку отдельный номер и сохранить баллы за остальные ответы. |

<details>
<summary><strong>Учебная библиотека, пробники и аналитика</strong></summary>

- [Библиотека](docs/LEARNING_CATALOG_API.md) и [банк упражнений](docs/EXERCISE_BANK.md) находятся в «Заданиях». Интерактивное назначение закрепляет версию материала, которую откроет [плеер](docs/LEARNING_PLAYER.md).
- [Пробники](docs/STUDY_SESSIONS.md) используют серверный таймер. Часть ответов проверяется автоматически, развёрнутые решения проверяет преподаватель. [Аналитика](docs/LEARNING_ANALYTICS.md) показывает ошибки по темам и помогает подобрать [повторение](docs/LEARNING_REWARDS.md).
- [Импорт PDF](docs/PDF_IMPORT.md) предусматривает ручную сверку распознанных заданий перед публикацией. [HTML-уроки](docs/HTML_LESSONS.md) открываются на отдельном хосте в изолированном окне. Для контрольных с подтверждённой оценкой используйте серверную проверку.

</details>

### Семья и оплата

**Доступ.** Ученик разрешает доступ в разделе **Семья**, родитель принимает личное приглашение. Родителю доступна [учебная сводка](docs/FAMILY_ACCESS.md). Личный чат ученика с преподавателем остаётся закрытым. Для [отдельного семейного диалога](docs/MESSAGING.md#семейные-диалоги) требуется дополнительное разрешение. Миграции его автоматически не выдают.

**Оплата.** Для доступа к оплатам и возвратам повторно введите пароль. Подтверждение действует пять минут. После проверки чека преподаватель подтверждает зачисление занятий.

**Напоминания.** Для одной пары преподавателя и ученика допускается одно неоплаченное занятие. Ученик и подключённые родители получают напоминания через сутки после появления долга, затем на 3-й, 6-й, 9-й день и далее каждые три дня. На время проверки чека напоминания приостанавливаются, после погашения долга прекращаются.

**Возврат.** В истории подтверждённых оплат плательщик выбирает **Запросить возврат** и подтверждает действие. Преподаватель получает уведомление и одну заявку в **Семья → Запросы на возврат**. Он принимает решение и переводит деньги вручную. Баланс при подаче заявки не меняется.

## Архитектура

В текущей версии запросы обслуживает модульный Go API. Обработчик PDF и боты работают отдельными процессами. Переход к [архитектуре V2](docs/architecture/V2_MICROSERVICES.md) идёт поэтапно.

**[План перехода к V2](docs/architecture/REPET_V2_PLAN.md)** · [Владение данными](docs/architecture/REPET_V2_PLAN.md#владение-данными) · [Порядок перехода](docs/architecture/REPET_V2_PLAN.md#порядок-перехода) · [Откат](docs/architecture/REPET_V2_PLAN.md#переключение-и-откат)

```mermaid
flowchart LR
    Browser["Браузер"] --> Web["Next.js · React"]
    Web -->|/api/v1| Core["Go API"]
    Browser -->|"HTML · отдельный хост"| Core
    Core --> DB[("PostgreSQL")]
    Core --> Files["Приватные файлы"]
    Core --> PDF["PDF · Poppler"]
    Core --> Mail["SMTP · Mailpit локально"]
    Bots["Telegram / ВК"] -->|Внутренний API| Core
    classDef app fill:#e1eddf,stroke:#3f7659,color:#234334
    classDef storage fill:#fbe8d5,stroke:#c46b39,color:#5a341e
    classDef edge fill:#faf7f2,stroke:#a99d8d,color:#2f2a24
    class Web,Core app
    class DB,Files storage
    class Browser,Bots,Mail,PDF edge
```

### Где искать код

- **Интерфейс** · [Маршруты Next.js](apps/web/app) · [Компоненты React](apps/web/features) · [API-клиент на TypeScript](apps/web/shared/api)
- **Сервер** · [Точки входа](services/core/cmd) · [HTTP](services/core/internal/httpapi) · [Прикладная логика](services/core/internal/application)
- **Данные** · [Хранилище](services/core/internal/store) · [Миграции](services/core/migrations) · [Модель данных](docs/architecture/DATA_MODEL.md)
- **Контракты** · [OpenAPI](packages/contracts/openapi/core-compatibility.yaml) · [AsyncAPI](packages/contracts/asyncapi)
- **Инфраструктура** · [Развёртывание](deploy) · [Мониторинг](infrastructure/monitoring/README.md) · [Скрипты](scripts)

### Безопасность

API проверяет права на каждый ресурс. Ссылка в сообщении сама по себе не даёт доступа к файлу или работе. В обычный чат можно загрузить PNG, JPEG или TXT до 4 МиБ. Для PDF с решением используйте форму сдачи задания.

[Обзор архитектуры](docs/architecture/OVERVIEW.md) · [Матрица доступа](docs/P0_ACCESS_MATRIX.md) · [Изоляция преподавателей](docs/TEACHER_ISOLATION.md) · [Контракт семейного кабинета](packages/contracts/openapi/family.yaml)

## Разработка

Для запуска из исходников нужны Go 1.26+, Node.js 22 и pnpm 11.19.0. Версии для CI закреплены в [workflow](.github/workflows/ci.yml). Команды выполняются из корня репозитория.

<details>
<summary><strong>Запустить Go и Next.js локально, оставив PostgreSQL и Mailpit в Docker</strong></summary>

Если уже запущен полный стек, сначала выполните `docker compose down`. Пример использует стандартные порты и настройки из [`.env.example`](.env.example). Перед загрузкой существующего `.env` в оболочку убедитесь, что он содержит только доверенные локальные настройки.

**Терминал 1.** Создайте роли, примените миграции и запустите API.

```sh
test -e .env || cp .env.example .env
docker compose up --build -d --wait postgres mailpit
docker compose run --rm --no-deps db-setup
set -a
. ./.env
set +a
DATABASE_URL='postgres://repet_migrate:local-migrate@127.0.0.1:5432/tutor_platform?sslmode=disable&search_path=public' make migrate
HTTP_ADDR=127.0.0.1:8080 HTML_PREVIEW_ADDR=127.0.0.1:8081 make api
```

**Терминал 2.** Установите зависимости и запустите веб.

```sh
set -a
. ./.env
set +a
(cd apps/web && pnpm install --frozen-lockfile --ignore-scripts)
(cd apps/web && pnpm dev --hostname 127.0.0.1)
```

Для выдачи приглашения в этом режиме загрузите тот же `.env` в отдельном терминале и выполните `(cd services/core && go run ./cmd/api -issue-tutor-invite teacher@example.test)`.

**Терминал 3.** Для импорта PDF установите Poppler и запустите обработчик.

```sh
(cd services/core && PDF_WORKER_ADDR=127.0.0.1:8092 go run ./cmd/pdf-extractor)
```

</details>

## Проверки

```sh
(cd apps/web && pnpm install --frozen-lockfile --ignore-scripts)
make test
make lint
make typecheck
(cd apps/web && pnpm test:exercise-engine)
make web-build
```

`make test` запускает тесты Go. **Без `TEST_DATABASE_URL` интеграционные тесты PostgreSQL пропускаются.** Для проверки гонок используйте `make race`, для сверки маршрутов и контрактов — `make access-inventory` и `ruby scripts/check-openapi.rb`.

<details>
<summary><strong>Интеграционные тесты с PostgreSQL</strong></summary>

Используйте отдельную пустую БД с правом применения миграций. Пример рассчитан на локальный Compose и порт 5432. Для повторного прогона выберите новое имя и замените его в обеих командах.

```sh
docker compose up --build -d --wait postgres
docker compose exec -T postgres createdb -U tutor repet_integration_test
TEST_DATABASE_URL='postgres://tutor:tutor@127.0.0.1:5432/repet_integration_test?sslmode=disable' make test
```

</details>

<details>
<summary><strong>Браузерные сценарии с Chromium и локальным имитатором Telegram</strong></summary>

Скрипт собирает Next.js и запускает API, веб, просмотр HTML и обработчик PDF. Понадобятся Poppler, клиент PostgreSQL, Python 3 с Pillow и ReportLab, а для Telegram ещё и OpenSSL. Освободите порты 3100, 8180, 8181, 8192, 3143, 8182 и 8193.

Начните в новом терминале со свежими БД и отдельным Mailpit. Оставьте `DATABASE_MIGRATIONS_EXTERNAL` незаданной, чтобы API применил миграции в пустой базе. Имена обеих тестовых баз проверяет скрипт. Запускайте наборы по очереди в одном терминале.

```sh
unset DATABASE_MIGRATIONS_EXTERNAL
docker compose up --build -d --wait postgres mailpit
docker compose exec -T postgres createdb -U tutor repet_integration_preview
docker compose exec -T postgres createdb -U tutor repet_e2e_ci_telegram

npm install --prefix tmp/browser-tools --ignore-scripts --no-audit --no-fund playwright@1.58.2
tmp/browser-tools/node_modules/.bin/playwright install chromium
REPET_PLAYWRIGHT_MODULE="$(node -p 'require.resolve("playwright/test", { paths: [process.cwd() + "/tmp/browser-tools"] })')"
export REPET_PLAYWRIGHT_MODULE

REPET_E2E_AUTH_DATABASE_URL='postgres://tutor:tutor@127.0.0.1:5432/repet_integration_preview?sslmode=disable' sh scripts/ci-browser.sh
REPET_E2E_AUTH_DATABASE_URL='postgres://tutor:tutor@127.0.0.1:5432/repet_e2e_ci_telegram?sslmode=disable' sh scripts/ci-browser.sh --telegram
```

Чтобы проверить только чат, добавьте `apps/web/tests/messages.e2e.mjs` в конец команды первого набора и пропустите запуск с `--telegram`. Telegram использует временные ключи и локальный имитатор. Журналы находятся в `tmp/ci-browser-logs/`. [Описание сценариев](apps/web/tests/README.md)

</details>

[Процесс разработки](docs/CODEX_WORKFLOW.md) · [Журнал проверок](docs/CODEX_PROGRESS.md) · [Результаты предыдущей приёмки](docs/RELEASE_REMEDIATION.md)

## Выпуск

Эта ветка предназначена для локальной разработки и приёмки. В [отчёте о проверках](docs/PRODUCTION_10_10.md) отмечены результаты и открытые вопросы. До запуска с реальными семьями остаются проверка целевого стенда, восстановление на реальном объёме данных, длительный нагрузочный тест и согласование порядка выдачи прав на семейный чат.

- [Подготовка сервера](docs/SERVER_LAUNCH.md) · [Параметры окружения](.env.production.example) · [Compose для сервера](compose.prod.yml). Для приложения и HTML-превью нужны разные хосты. Передавайте секреты через файлы. Настройте HTTPS, SMTP с STARTTLS и подтверждение почты.
- [Резервное копирование и восстановление](docs/P1_DISASTER_RECOVERY.md). Сохраняйте базу и приватные файлы вместе. Перед обновлением проверьте восстановление в изолированном окружении.
- [Подключение Telegram](docs/runbooks/LEARNING_TELEGRAM.md) · [Подключение ВК](docs/runbooks/LEARNING_VK.md). Доступ к внутреннему API ботов ограничьте закрытой сетью.
- [Критерии пилота](docs/PRODUCTION_READINESS.md) · [Правила выпуска](docs/P1_CICD.md) · [Workflow выпуска](.github/workflows/release.yml)

---

**Проект** · [История изменений](CHANGELOG.md) · [Версии](docs/LATEST_VERSION.md) · [Планы](docs/REPET_ROADMAP.md) · [Правила проекта](AGENTS.md)

**Дизайн** · [Дизайн-система](design/DESIGN_SYSTEM_WARM_STUDY.md) · [Макеты](design/REFERENCE_MAP.md)

**Лицензии** · [Сторонние компоненты](THIRD_PARTY_NOTICES.md) · [Учебные материалы](docs/LICENSE_POLICY.md)
