# Репет

«Репет» — платформа для индивидуальных занятий. Преподаватель планирует уроки, назначает и проверяет домашние работы. Ученик видит расписание, сдаёт задания и отслеживает результаты. Родитель с согласия ребёнка получает доступ к семейному кабинету.

[Быстрый старт](#быстрый-старт) · [Что умеет Репет](#что-умеет-репет) · [Архитектура](#архитектура) · [Проверки](#проверки) · [Свой сервер](#свой-сервер)

**Статус.** Рабочая версия для локальной разработки и тестовой приёмки. 28 декабря 2026 года в ветке `codex/repet-release-checks` локально прошли 33 браузерных теста кабинета и два сценария Telegram. Допуск реальных пользователей оформляется после проверки целевого сервера и утверждения правил обработки данных. [Актуальная версия](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LATEST_VERSION.md) · [Журнал проверок](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/CODEX_PROGRESS.md#проверка-обычного-браузерного-набора-28-декабря-2026-года) · [Критерии пилота](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/PRODUCTION_READINESS.md)

На этой странице описана актуальная ветка разработки. Команда клонирования ниже выберет её автоматически. [Исходники актуальной версии](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks)

## Быстрый старт

Нужны Git, Docker с BuildKit и Docker Compose V2. Go, Node.js и Poppler устанавливаются в контейнеры при сборке.

```sh
git clone --branch codex/repet-release-checks https://github.com/maxmashevsky-bit/repet.git
cd repet
docker compose up --build -d --wait
```

| Адрес по умолчанию | Для чего |
| --- | --- |
| [127.0.0.1:3000/register](http://127.0.0.1:3000/register) | Регистрация и вход |
| [127.0.0.1:8025](http://127.0.0.1:8025) | Mailpit, локальные письма подтверждения и восстановления |
| [127.0.0.1:8080/readyz](http://127.0.0.1:8080/readyz) | Готовность API |
| `http://html.localhost:8081` | Отдельный хост для просмотра HTML через ссылки из кабинета |

Compose ждёт готовности PostgreSQL, создаёт роли через `db-setup` и применяет миграции через `db-migrate`. API запускается с ролью приложения. Mailpit перехватывает тестовую почту.

### Первый урок и домашнее задание

1. **Преподаватель.** Получите ссылку для тестового адреса. Откройте её, зарегистрируйтесь с тем же email, подтвердите адрес через Mailpit и примите приглашение.

   ```sh
   docker compose exec -T api /app/api -issue-tutor-invite teacher@example.test
   ```

2. **Ученик.** Преподаватель создаёт приглашение по email ученика. Ученик регистрируется с этим адресом, подтверждает почту и принимает приглашение. Открытая регистрация создаёт аккаунт ученика.
3. **Занятие и ДЗ.** Преподаватель создаёт занятие в «Календаре» и назначает работу в «Заданиях». Ученик отправляет ответ, преподаватель проверяет его и оставляет баллы или комментарий.
4. **Родитель.** Ученик разрешает доступ в разделе «Семья». Родитель принимает личную ссылку под приглашённым email и открывает кабинет ребёнка. [Семейный доступ](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/FAMILY_ACCESS.md)

Для разных аккаунтов удобно использовать отдельные профили браузера. Почтовую ссылку открывайте в профиле с сеансом нужного аккаунта. Используйте тот же хост и порт, что заданы в `APP_PUBLIC_URL`.

<details>
<summary>Порты, журналы и остановка</summary>

Compose публикует порты на loopback. Порты веба, API, HTML-превью, PostgreSQL, Mailpit и SMTP задаются переменными `WEB_PORT`, `API_PORT`, `HTML_PREVIEW_PORT`, `POSTGRES_PORT`, `MAILPIT_PORT` и `SMTP_PORT`. Если меняете публичный адрес веба, проверьте `APP_PUBLIC_URL`. При смене адреса HTML-превью пересоберите веб.

```sh
docker compose ps -a
docker compose logs --tail=100 db-setup db-migrate api web
docker compose down
```

Обычная остановка сохраняет тома базы и файлов. Ключ `-v` удаляет тома и данные.

</details>

## Что умеет Репет

Основное меню содержит четыре раздела: **Главное**, **Сообщения**, **Календарь** и **Задания**. Инструменты преподавателя открываются с главной, а библиотека находится в «Заданиях».

| Возможность | Как работает |
| --- | --- |
| **Расписание и ученики** | Карточки, ставки, длительности и типовая неделя. Занятия переносятся в календарь для связанных аккаунтов. [Планировщик](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/TUTOR_PLANNER.md) |
| **Задания и проверка** | Текстовые ответы, фото, PDF и интерактивные упражнения. Преподаватель может вернуть работу на доработку. Интерактивное назначение закрепляет версию материала. [Назначения](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LEARNING_ASSIGNMENTS.md) · [Плеер](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LEARNING_PLAYER.md) |
| **Библиотека и банк упражнений** | Курсы, темы, публикация версий, подборки и поиск по классу, теме и формату. Решения хранятся отдельно. [Каталог](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LEARNING_CATALOG_API.md) · [Банк](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/EXERCISE_BANK.md) |
| **Импорт HTML и PDF** | HTML открывается в изолированном просмотре. PDF проходит извлечение и ручную сверку текста, рисунков и ответов перед публикацией. [HTML](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/HTML_LESSONS.md) · [PDF](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/PDF_IMPORT.md) |
| **Тренировки, пробники и прогресс** | Авторские варианты, серверный таймер, автопроверка и очередь ручной проверки. Баллы учебные. В аналитике видны темы, ошибки и задания для повторения. [Пробники](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/STUDY_SESSIONS.md) · [Аналитика](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LEARNING_ANALYTICS.md) · [Повторение](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LEARNING_REWARDS.md) |
| **Семья и оплата** | Родитель видит разрешённые учебные данные по активной связи. Чек отправляется на проверку преподавателю, а баланс занятий меняется после подтверждения. Для оплаты в кабинете требуется повторное подтверждение пароля. [Семья](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/FAMILY_ACCESS.md) · [Контракт оплаты](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/packages/contracts/openapi/family.yaml) |
| **Чат и уведомления** | Приватные диалоги, вложения и переходы к урокам и заданиям. Telegram и ВК доставляют учебные уведомления после привязки. Общий Telegram-бот также работает с заявками, рабочим планом и чеками. [Сообщения](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/MESSAGING.md) · [Telegram](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/runbooks/LEARNING_TELEGRAM.md) · [ВК](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/runbooks/LEARNING_VK.md) |

## Архитектура

```mermaid
flowchart LR
    Browser["Браузер"] --> Web["Next.js · React · TypeScript"]
    Web -->|"/api/v1"| Core["Go API · services/core"]
    Core --> DB[("PostgreSQL")]
    Core --> Files["Приватное хранилище файлов"]
    Core --> PDF["PDF worker · Poppler"]
    Core --> Mail["SMTP · Mailpit локально"]
    Browser --> Preview["HTML-превью · отдельный хост"]
    Preview --> DB
    Bots["Telegram / ВК"] --> Private["Внутренний API ботов"]
    Private --> Core
```

API развёртывается как модульный монолит. PDF-обработчик и боты запускаются отдельными процессами. HTML-превью обслуживает отдельный listener Go API. Каталоги page-BFF и доменных сервисов описывают целевые границы V2. [Текущая архитектура](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/architecture/OVERVIEW.md) · [Границы V2](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/architecture/V2_MICROSERVICES.md)

| Путь | Содержимое |
| --- | --- |
| [`apps/web/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/apps/web) | Маршруты Next.js в `app/`, функции продукта в `features/`, общий API-клиент в `shared/api/` |
| [`services/core/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/services/core) | Точки входа в `cmd/`, HTTP и данные в `internal/`, версионируемые SQL-миграции в `migrations/` |
| [`packages/contracts/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/packages/contracts) | OpenAPI для HTTP и AsyncAPI для описания событий |
| [`deploy/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/deploy) и [`infrastructure/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/infrastructure) | Прокси, настройка PostgreSQL, конфигурации ботов и мониторинга |
| [`scripts/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/scripts) и [`docs/`](https://github.com/maxmashevsky-bit/repet/tree/codex/repet-release-checks/docs) | Приёмка, упаковка, восстановление и инструкции |

### Доступ и учебные данные

- Права проверяет API для каждого ресурса. Семейная связь даёт доступ к отдельному учебному отчёту. Личная переписка, ответы ребёнка и ключи остаются закрыты. [Матрица доступа](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/P0_ACCESS_MATRIX.md) · [Изоляция преподавателей](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/TEACHER_ISOLATION.md)
- HTML-превью открывается на другом хосте в sandbox. Баллы, вычисленные внутри старых HTML-уроков, считаются непроверенными. Для защищённой контрольной нужен материал с серверной проверкой. [HTML-уроки](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/HTML_LESSONS.md)
- Учебные файлы выдаются после проверки доступа. Загрузка PDF проходит через закрытый обработчик. При использовании чужих учебных материалов фиксируйте источник и права. [PDF-импорт](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/PDF_IMPORT.md) · [Политика лицензий](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/LICENSE_POLICY.md)

## Разработка без контейнеров приложения

Для API используйте Go 1.26 или новее. CI использует Go 1.27.4. Для веба нужны Node.js 22 или новее и pnpm 11.19.0. Docker здесь нужен только для PostgreSQL, Mailpit и подготовки ролей.

Команды ниже рассчитаны на свежую рабочую копию и порты по умолчанию.

```sh
test -e .env || cp .env.example .env
docker compose up --build -d --wait postgres mailpit
docker compose run --rm --no-deps db-setup
(cd apps/web && pnpm install --frozen-lockfile --ignore-scripts)
set -a
. ./.env
set +a
DATABASE_URL='postgres://repet_migrate:local-migrate@127.0.0.1:5432/tutor_platform?sslmode=disable&search_path=public' make migrate
HTTP_ADDR=127.0.0.1:8080 HTML_PREVIEW_ADDR=127.0.0.1:8081 make api
```

В другом терминале из корня:

```sh
set -a
. ./.env
set +a
(cd apps/web && pnpm dev --hostname 127.0.0.1)
```

`DATABASE_URL` в [.env.example](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/.env.example) использует роль приложения. Для миграций нужна отдельная роль `repet_migrate`. Next.js направляет запросы к Go по `API_INTERNAL_URL`. Если HTML-превью не открывается, проверьте `HTML_PREVIEW_PUBLIC_URL` в API и вебе и соответствие отдельного хоста.

Для импорта и проверки PDF-вложений установите Poppler и запустите worker в отдельном терминале. URL в `.env.example` уже соответствует этой команде.

```sh
(cd services/core && PDF_WORKER_ADDR=127.0.0.1:8092 go run ./cmd/pdf-extractor)
```

## Проверки

```sh
(cd apps/web && pnpm install --frozen-lockfile --ignore-scripts)
make test
make lint
make typecheck
make web-build
(cd apps/web && pnpm test:exercise-engine)
```

`make race` проверяет гонки в Go. `make access-inventory` сверяет зарегистрированные маршруты с матрицей доступа. Без `TEST_DATABASE_URL` проверки с PostgreSQL пропускаются. Для них используйте отдельную одноразовую базу с правом применения миграций.

<details>
<summary>Интеграционные и браузерные тесты</summary>

Пример для локального PostgreSQL из `compose.yml`. Команда `createdb` создаёт пустую тестовую БД. Для другого прогона используйте новое имя.

```sh
docker compose exec -T postgres createdb -U tutor repet_integration_test
TEST_DATABASE_URL='postgres://tutor:tutor@127.0.0.1:5432/repet_integration_test?sslmode=disable' make test
```

Браузерный скрипт собирает Next.js и поднимает веб, API, HTML-превью и PDF worker. Для обычного набора установите Poppler, клиент PostgreSQL, Python с Pillow и ReportLab. Telegram дополнительно использует OpenSSL. Скрипт занимает локальные порты 3100, 8180, 8181 и 8192, а в режиме Telegram ещё 3143, 8182 и 8193. Чтобы освободить их и избежать конфликтов с основным стеком, оставьте запущенными только PostgreSQL и Mailpit. Для каждого режима нужна отдельная пустая база.

| Команда | База | Что проверяет |
| --- | --- | --- |
| `sh scripts/ci-browser.sh` | `repet_integration_preview` | Кабинет, почту, каталог, задания, семью, HTML и PDF |
| `sh scripts/ci-browser.sh --telegram` | `repet_e2e_ci_telegram` | TLS через локальный прокси, подтверждение привязки, уведомления, чеки и учёт занятий |

Установите Chromium через Playwright в отдельный каталог. Подготовьте базы и запускайте проверки из корня по очереди.

```sh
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

Telegram использует локальный эмулятор и временные тестовые ключи. Журналы пишутся в `tmp/ci-browser-logs/`. Полный пример подготовки окружения есть в GitHub Actions. [Сценарии](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/apps/web/tests/README.md) · [Workflow CI](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/.github/workflows/ci.yml)

</details>

## Свой сервер

Для развёртывания используйте [инструкцию оператора](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/SERVER_LAUNCH.md), [пример настроек](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/.env.production.example) и [production Compose](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/compose.prod.yml).

- **Сеть.** Caddy принимает внешний HTTPS-трафик. Для приложения и HTML-превью нужны разные имена хостов. PostgreSQL, PDF worker и внутренний API ботов остаются в закрытых сетях.
- **Секреты и почта.** Настройте SMTP с STARTTLS и передавайте пароли и токены файлами через Docker secrets. Подтверждение почты обязательно в production. Для привязки преподавателя к общему Telegram-боту настройте MFA. [Запуск Telegram](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/runbooks/LEARNING_TELEGRAM.md) · [Запуск ВК](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/runbooks/LEARNING_VK.md)
- **Обновление и данные.** Перед обновлением сохраните PostgreSQL и приватные файлы. Проверьте восстановление на отдельном окружении и храните резервную копию вне сервера. `sh scripts/package-server.sh` упаковывает исходники для переноса. [Восстановление](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/P1_DISASTER_RECOVERY.md) · [Мониторинг](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/infrastructure/monitoring/README.md)
- **Выпуск.** GitHub workflow запускается вручную для тега в истории `main` с успешным CI на том же SHA. Выгрузка образов в GHCR требует отдельного параметра. [Правила выпуска](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/P1_CICD.md) · [Workflow](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/.github/workflows/release.yml)

## Документация проекта

- [OpenAPI текущего API](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/packages/contracts/openapi/core-compatibility.yaml) · [Модель данных](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/architecture/DATA_MODEL.md)
- [Журнал изменений](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/CHANGELOG.md) · [Дорожная карта](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/REPET_ROADMAP.md) · [Приёмка пилота](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/PRODUCTION_READINESS.md)
- [Правила работы с репозиторием](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/AGENTS.md) · [Процесс разработки](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/docs/CODEX_WORKFLOW.md) · [Сторонние компоненты](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/THIRD_PARTY_NOTICES.md)
- [Дизайн-система](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/design/DESIGN_SYSTEM_WARM_STUDY.md) · [Референсы интерфейса](https://github.com/maxmashevsky-bit/repet/blob/codex/repet-release-checks/design/REFERENCE_MAP.md)
