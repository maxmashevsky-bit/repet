# Матрица тестов P0

| Контур | Автоматизированные проверки | Границы доказательства |
| --- | --- | --- |
| Регистрация, вход, почта, reset | `TestHTTPAuthSecurityPostgres`, `TestEmailVerificationPostgres`, `TestTutorInvitationPostgres`, `TestBrowserWriteOrigin` | Реальный SMTP владельца и истечение сессии в браузере требуют приёмки |
| Активные сеансы и конфиденциальность | `TestAccountExportPostgres`, `TestApprovedAccountErasurePostgres`, сценарии сеансов | Экспорт включает разрешённую личную историю. Анонимизация выполняется только после одобрения оператором |
| Лимиты | Параллельные счётчики и две копии API в `TestHTTPAuthSecurityPostgres`, PostgreSQL run/race | Сценарии продуктивного окна и полная смесь записи требуют более длительного теста |
| Преподаватель и ученик | `TestTeachingIsolationPostgres`, `TestLearningCatalogPostgres`, `TestPlannerCalendarPostgres`, `TestAssignmentSubmissionRevisionPostgres`, `TestStudySessionsPostgres` | Отдельная браузерная проверка управляет окнами, вкладками и мобильными сценариями |
| Родитель | `TestFamilyAccessPostgres`, `TestTelegramBillingAndRemindersPostgres`, `family.e2e.mjs` | Чужие данные проверяются в двух семьях, массовый перебор каждой строки матрицы не выполнен |
| Диалоги, файлы, уведомления | `TestMessageReadsPostgres`, `TestChatAttachmentsPostgres`, `messages.e2e.mjs`, `integrated-tools.e2e.mjs` | Для устойчивости сообщений покрыты повтор, потеря ответа и отзыв связи |
| HTML, PDF, банк и аналитика | `TestHTMLLessonsPostgres`, `TestPDFImportsPostgres`, `TestExerciseBankPostgres`, `TestLearningAnalyticsPostgres` | Runtime тесты не заменяют проверку образов Poppler и Caddy |
| Конкурентность, БД и миграции | `make test` и `make race` с отдельной PostgreSQL. Повторный запуск и чистое создание проверяются обычными интеграциями | Обновление целевой копии и одновременная миграция должны иметь отдельный отчёт |
| Web UI | `pnpm test:exercise-engine`, TypeScript, ESLint, `next build --webpack`. Browser workflow запускает существующие `*.e2e.mjs` против Mailpit с проверкой почты | Результат CI учитывается после фактического запуска. Недоступность browser или сканера не считается PASS |
| Backup, restore и ingress | `scripts/tests/restore.test.mjs`, `scripts/tests/ingress-check.test.mjs`, `scripts/tests/restore-native.sh` | Native restore проверяет файлы и БД с моделируемым переключением контейнеров. RPO/RTO целевого хоста требуется измерить |

Рабочий сценарий браузерных тестов берёт только выделенную БД `repet_integration_preview` на loopback, отдельный Mailpit и временное хранилище. Начисления и внешние интеграции не тестируются на реальных данных. Полная приёмка требует результатов всех уровней, включая клавиатуру, мобильные экраны, задержку сети и отказ API.
