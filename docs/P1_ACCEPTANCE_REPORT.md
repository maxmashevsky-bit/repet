# Приёмка P1 · 29 ноября 2026 года

**Локальный инкремент проверен. P1 в целом открыт. Ограниченный пилот остаётся NO-GO.** [Статусы 12 этапов](P1_PROGRESS.md) · [Условия P0](PRODUCTION_READINESS.md)

| Проверка | Локальный результат |
| --- | --- |
| P0 и совместимость | `make test`, `make race` и `make lint` на локальной копии. ESLint выдал пять существующих предупреждений. Все 61 frontend unit и пять браузерных сценариев с Mailpit прошли. Остались полный охват P0 и целевые проверки |
| Наблюдаемость | Синтетические правила Prometheus, проверка Compose, Alertmanager доставил критический алерт локальному получателю. Эксплуатационная доставка владельцу и длительное окно SLO не измерены |
| Backend и PostgreSQL | Одиночная квота с 481,84 до 355,19 мкс в медиане, 40→28 аллокаций. Пять профилей Go и синтетический pg_stat_statements |
| Frontend | Standalone build и шесть лабораторных прогонов входа. Мобильный LCP 2,06–2,17 с, CLS 0, зарегистрированный Event Timing 232 мс. Полевой INP открыт |
| Архитектура и jobs | Use case входа, retry с jitter, истёкшие и терминальные leases PDF, отмена SMTP |
| Масштабирование | Один ключ отправки на двух API создал одно сообщение. Балансировщик и масштабирование Next.js/PDF в целевой топологии открыты |
| CI/CD | Пять локальных Linux/arm64 образов, smoke PostgreSQL 16 и Next.js, сохранённая строка при обновлении, readiness предыдущего API на текущей схеме. GitHub jobs, публикация, staging и откат всего целевого стека требуют проверки |
| DR | Локальный тест PostgreSQL и файлов с успешным rollback. Отдельный замер дал синтетические RPO 54,299 с и RTO 10,845 с. Зашифрованная копия restic прошла проверку и сравнение. Целевые RPO и RTO не измерены |
| Нагрузка | Короткий стресс до 250 VU и 1 296 RPS без ошибок, 10 полных экзаменов и пять PDF, spike, короткий soak и recovery. Эксплуатационный предел остаётся неизвестным |

## Файлы изменений

- Backend — `services/core/go.mod`, `go.sum`, `cmd/api/{main,diagnostics,diagnostics_test,tracing,tracing_test}.go`, `internal/identity/{login,login_test}.go`, `internal/httpapi/{auth_security,auth_security_integration_test,email_verification,mail,mail_test,metrics,middleware,middleware_test,pdf_integration_test,server,tutor_applications}.go`, `internal/store/{account_sessions,auth_limits,auth_limits_benchmark_test,lesson_reminders,operational_stats,pdf_imports,store}.go`.
- Наблюдаемость — `infrastructure/monitoring/` с prometheus, alerts, recording, Grafana, Alertmanager, optional Loki/Tempo/Alloy и фильтром JSON.
- Проверки и выпуск — `scripts/{p1-load.mjs,p1-load-study.mjs,p1-load.sh,p1-db-audit.sql,p1-web-lab.mjs,p1-release-build.sh,p1-release-smoke.sh,server-backup-offsite.sh}`, `Dockerfile`, `deploy/{release-base-images.env,backup.cron.example}`, `.github/workflows/{ci,release}.yml`, `CHANGELOG.md`.
- Документация — 14 файлов `docs/P1_*.md`, `docs/{CODEX_PROGRESS,CODEX_NEXT_RUN}.md`, `docs/architecture/OVERVIEW.md`.

Индекс Git и часть файлов облачной рабочей копии возвращали таймаут. Полные команды выполнялись в локальной копии `tmp/p1/check` на Go 1.27.4. Для недоступных файлов использованы одноимённые копии предыдущего прогона P0 с совпадающими размерами. Полный `git status` и побайтовую идентичность этих файлов подтвердить не удалось. Отсутствующий генерируемый `next-env.d.ts` создала сборка Next.js. [Исходный трекер](P0_PROGRESS.md)

`govulncheck` сообщил 0 вызываемых уязвимостей и пять находок в импортированных пакетах вне вызываемого кода. `actionlint` прошёл для CI и release. Локальный скан Go не закрывает проверку всех Docker-образов, secret scanning и контроль зависимостей frontend в GitHub CI. Go-отчёт (`../tmp/p1/govulncheck.log`)

## Приёмка владельцем и P2

Владелец согласует P0-сценарий регистрации и политику данных, подготовит отдельные целевые домены, SMTP, получателя alert и restic-хранилище, утвердит release tag и проверит правила защиты ветки. Затем инженерная приёмка проверит реальный rollback, восстановление с независимой площадки, RPO/RTO, длительную нагрузку и SLO.

Для P2 приоритетны завершение P0, проверка outbox и orphan-объектов, разделение ещё одного domain use case, трассы медленных путей активной учебной работы и многочасовые измерения. Выбор кеша, второго хоста и изменений схемы привязывается к измеренному ограничению. [Долг и риски](P1_TECHNICAL_DEBT.md)
