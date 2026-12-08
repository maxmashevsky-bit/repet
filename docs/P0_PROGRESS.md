# Трекер P0 · 29 ноября 2026 года

| Этап | Статус | Выполнено в этой проверке | Остаётся |
| --- | --- | --- | --- |
| P0.01 | IN_PROGRESS | Атомарные квоты PostgreSQL, пары IP/аккаунт, ограничения API и файлов, 429/Retry-After, метрики и конкурентный HTTP-тест | Проверить поведение полной реальной нагрузки, всех запрошенных групп и окно очистки при длительном потоке |
| P0.02 | IN_PROGRESS | Проверка Origin, активные сеансы и отзыв, фоновая очистка, минимизация логов, проверка одноразовых токенов | Ответ 409 при повторной регистрации раскрывает существование адреса. Целевые SMTP и smoke ещё закрыты для проверки |
| P0.03 | IN_PROGRESS | 185 маршрутов Go, сверка матрицы, отрицательные ACL-тесты семей, учебных данных и сеансов | Пройти оставшиеся методы и комбинации ролей на общей двухгрупповой fixture |
| P0.04 | IN_PROGRESS | Проверка изоляции HTML, повторная проверка почты, аудит встроенных исходников, существующие тесты PDF/вложений | Права на исходники, обработка orphan PDF и приёмка образов |
| P0.05 | IN_PROGRESS | SHA действий проверены, история Git и fail-closed Makefile, CI для анализаторов/образов и SPDX | Фактический результат GitHub jobs и подтверждение защиты `main` владельцем |
| P0.06 | IN_PROGRESS | Go, race, миграции на PostgreSQL, TypeScript, ESLint, 61 frontend unit, 5 браузерных проверок с подтверждением почты | Остальные браузерные наборы, целевой PostgreSQL и production smoke |
| P0.07 | BLOCKED | Запись версий согласия, экспорт профиля, идемпотентный запрос на удаление, инвентарь данных | Владелец и юрист утверждают сроки, исполнителя и правила обработки совместных данных. Полный экспорт и исполнение удаления остаются открыты |
| P0.08 | BLOCKED | Метрики и Prometheus-правила, 10/25/50/100 VU на loopback, аудит Compose, сценарии восстановления | Для приёмки нужны целевой mini-PC, внешние копии, получатели алертов и разрешение на целевой smoke. Нагрузка на запись остаётся открытой |

## Исходные проверки

`make test` прошёл на изолированной PostgreSQL 18.1, `make lint` без ошибок с предупреждениями прежних компонентов, TypeScript и 61 frontend-тест прошли. Среда macOS arm64. Из-за недоступных файлов в локальном облачном каталоге Go/Next.js проверялись в локальной копии исходников с читаемыми копиями прежних миграций. Основной `.git/index` возвращал таймаут чтения, поэтому текущая рабочая копия не подтверждена через полный `git status`. HEAD рабочей ветки был `6f22d089`.

## Проверки текущих изменений

- Отдельные прогоны после этапов .01 и .02 на PostgreSQL прошли.
- `make test` и повтор `make race` прошли на PostgreSQL 18.1. Первый race-прогон прервался по трёхминутному таймауту на bcrypt. Повтор с восьмиминутным таймаутом и двумя одновременно тестируемыми пакетами завершился без обнаруженных гонок.
- Две параллельные миграции 0037→0039 завершились. В PostgreSQL осталась синтетическая запись, созданная до обновления, и ровно две новых записи в журнале миграций. [Матрица тестов](P0_TEST_MATRIX.md)
- Проверка состава HTTP-маршрутов и 61 unit-тест frontend прошли. TypeScript и ESLint прошли, ESLint выдал пять прежних предупреждений. Production-сборка Next.js с `--webpack` прошла отдельным Node. Node из desktop-приложения не загрузил SWC из-за проверки Team ID.
- Playwright и настоящий локальный Mailpit на отдельной PostgreSQL дали 5 PASS. Проверены регистрация обеих ролей, подтверждение, новое окно письма, ограничения неподтверждённого аккаунта, семейный кабинет, отзыв доступа и мессенджер двух клиентов. Остальные браузерные тесты не вошли в этот прогон.
- Production-цели Docker `api` и `web` собраны. Trivy для проверенного API-образа не сообщил HIGH/CRITICAL, Syft выпустил его SPDX. Полный отчёт по всем образам к завершению проверки не получен.
- `govulncheck` с Go 1.27.4 сообщил 0 вызываемых уязвимостей и 4 находки вне вызываемого кода. Go 1.27.0 показал 12 вызываемых находок стандартной библиотеки, исправленных к 1.27.4. `pnpm audit --audit-level high` прошёл с двумя moderate и без high/critical.
- 33 регрессионные проверки подтвердили распространение ошибок security-целей Makefile. `gosec` завершился ошибкой импорта типов, сборка `go-licenses` остановилась на несовместимости версии `x/tools`. Полный результат Gitleaks не получен. Staticcheck 0.8.2 прочитал Go 1.27.4 и выявил замечания. Код исправлен, завершающий повтор после этих исправлений ещё не подтверждён.
- Native backup/restore прошёл на PostgreSQL 18.1 с реальными `pg_dump`/`pg_restore` и приватным файлом. Отброшены повреждённый архив и копия без PDF. Подтверждены откат после тестового сбоя и успешное переключение. Compose lifecycle моделировался адаптированной локальной fixture, весь прогон занял около 43 секунд. RPO и RTO production остаются открыты.
- Нагрузка чтения по четырём ступеням измерена. [Результат](P0_LOAD_TEST_REPORT.md)
- Решение о пилоте и внешние зависимости сведены в [приёмке](PRODUCTION_READINESS.md).

## Изменённые файлы

- API и хранилище: `services/core/cmd/{api,access-routes,pdf-extractor}/main.go`, `services/core/internal/config/{config,rate_limits}.go`, `services/core/internal/httpapi/{account_privacy,account_sessions,auth_security,auth_security_integration_test,email_verification,html_lessons,metrics,middleware,middleware_test,rate_limits,server,telegram_bridge,tutor_applications}.go`, `services/core/internal/store/{account_privacy,account_sessions,auth_limits,html_lessons,html_replay_security_integration_test,operational_stats,product}.go`, миграции 0038 и 0039.
- Замечания Staticcheck: `services/core/internal/backup/stage.go`, `services/core/internal/htmlcontent/metadata_test.go`, `services/core/internal/pdfextract/server.go`, `services/core/internal/store/catalog.go`, `services/core/internal/telegram/{application,pairing}.go`.
- Web: `apps/web/features/settings/{AccountPrivacy,AccountSessions,SettingsPage}.tsx`, `apps/web/shared/api/client.ts`, `apps/web/app/(public)/{privacy,terms}/page.tsx`.
- Инфраструктура и проверки: `.github/workflows/ci.yml`, `.github/dependabot.yml`, `Makefile`, `compose.yml`, `compose.prod.yml`, `deploy/backup.cron.example`, `scripts/{check-access-inventory.sh,ci-browser.sh,ci-image-security.sh,p0-load.mjs}`, `scripts/tests/security-targets.sh`, `infrastructure/monitoring/{README.md,alerts.yml,prometheus.example.yml}`.
- Документация: `README.md`, `docs/{CODEX_NEXT_RUN,CODEX_PROGRESS,SERVER_LAUNCH,PRODUCTION_READINESS,P0_HARDENING_PLAN,P0_PROGRESS,P0_SECURITY_AUDIT,P0_ACCESS_MATRIX,P0_TEST_MATRIX,P0_PRIVACY_AUDIT,P0_LOAD_TEST_REPORT}.md`, `docs/architecture/OVERVIEW.md`.
