# Матрица доступа HTTP

Снимок регистрации маршрутов на 29 ноября 2026 года. Условия сверены по маршрутизатору и обработчикам групп. Это инвентарь для дальнейшей проверки каждого пути, а не свидетельство отдельного теста для каждой строки. Родитель использует обычный аккаунт ученика с активным разрешением на конкретного ребёнка.

| Код | Гость | Преподаватель | Ученик | Родитель | Администратор | Почта не подтверждена | Сеанс отозван |
| --- | --- | --- | --- | --- | --- | --- | --- |
| О | По условию | По условию | По условию | По условию | По условию | По условию | Только как гость |
| С | 401 | По ресурсу | По ресурсу | Собственный аккаунт плюс явный семейный доступ | Только явно разрешённая политика | 403 | 401 |
| И | 401 | Свой аккаунт | Свой аккаунт | Свой аккаунт | Свой аккаунт | Свой аккаунт | 401 |
| Т | 401 без секрета | Настроенный подтверждённый преподаватель через доверенный бот | Запрет | Запрет | Запрет | 403 | Веб-сеанс не используется |
| П | По preview-токену | По токену | По токену | По исходному ACL | По исходному ACL | 404 при включённой проверке | Отзыв веб-сеанса не отзывает отдельный токен просмотра. Срок до 5 минут |

OPTIONS обрабатывается CORS middleware без выдачи данных. Семейная связь не выдаёт право читать личную переписку, закрытые ответы и обычный API ребёнка. После отзыва связи блокируются ресурсы, использующие эту связь. У опубликованного материала может быть самостоятельное основание доступа.

Next.js отдельно защищает /lesson-content/{slug} серверной проверкой преподавателя. Публичные страницы и формы не содержат проекций кабинетов. Исходный HTML остается доступен получателю исходников репозитория.

## Инвентарь

Сверка с маршрутизатором выполняется командой sh scripts/check-access-inventory.sh.

| Поверхность | Метод | Маршрут | Допуск | Условие ресурса |
| --- | --- | --- | --- | --- |
| core | DELETE | `/api/v1/auth/sessions/others` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | DELETE | `/api/v1/auth/sessions/{sessionID}` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | DELETE | `/api/v1/exercise-sets/{setID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | DELETE | `/api/v1/messages/conversations/{conversationID}/files/{fileID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/account/deletion-request` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/account/export-profile` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/assignments` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | GET | `/api/v1/assignments/{assignmentID}` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | GET | `/api/v1/assignments/{assignmentID}/learning-results` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | GET | `/api/v1/auth/sessions` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/bank-collections` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/bank-collections/{collectionID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/calendar/lessons` | С | Участник, администратор в пределах организации |
| core | GET | `/api/v1/catalog/courses` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/courses/{courseID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/courses/{courseID}/topics` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/answer-keys` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/attempts` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/exercises` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/exercises/{exerciseID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/answers` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/exercises/{exerciseID}/solution` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/shares` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/versions` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/versions/{number}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{lessonID}/pdf-source` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/shared-lessons` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/shared-lessons/{shareID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/topics/{topicID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/dashboard` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/exam-specifications` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exam-specifications/{specID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank/facets` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank/{bankID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank/{bankID}/answer-key` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-sets` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/family/children/{studentID}` | С | Активное разрешение на конкретного ребёнка |
| core | GET | `/api/v1/family/links` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | GET | `/api/v1/family/payments/pending` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | GET | `/api/v1/family/payments/{paymentID}/receipt` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | GET | `/api/v1/family/relations/{relationID}/payments` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | GET | `/api/v1/family/students/{studentID}/billing` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | GET | `/api/v1/family/students/{studentID}/notes` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | GET | `/api/v1/html-lessons` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/html-lessons/{htmlID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/html-lessons/{htmlID}/source` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/html-lessons/{htmlID}/versions` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/learning-analytics/students` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/learning-analytics/{studentID}` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/learning-review-checks` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/learning-review-sessions/{reviewID}` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/learning-reviews/{studentID}` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/learning-rewards/{studentID}` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/learning-rewards/{studentID}/preference` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/lessons` | С | Участник, администратор в пределах организации |
| core | GET | `/api/v1/lessons/{lessonID}` | С | Участник, администратор в пределах организации |
| core | GET | `/api/v1/lessons/{lessonID}/workflow` | С | Преподаватель активной собственной связи |
| core | GET | `/api/v1/me` | И | Собственный аккаунт |
| core | GET | `/api/v1/messages/conversations` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/assignments/{assignmentID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/files/{fileID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/references` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/notifications` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/pdf-assets/{assetID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/pdf-imports` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/pdf-imports/{pdfID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/pdf-imports/{pdfID}/source` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/profile` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/relations` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/study-reviews` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/study-sessions` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/study-sessions/{sessionID}` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | GET | `/api/v1/teaching-preferences` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/telegram/applications` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/calendar/lessons` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/lessons/{lessonID}/workflow` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/payments/pending` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/payments/{paymentID}/receipt` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/planner` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/relations/{relationID}/billing` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/telegram/reminders` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | GET | `/api/v1/tutor-applications` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/tutor-planner` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/healthz` | О | Доступность процесса |
| core | GET | `/metrics` | О | Внутренняя сеть Compose |
| core | GET | `/readyz` | О | Доступность PostgreSQL |
| core | PATCH | `/api/v1/family/payments/{paymentID}` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | PATCH | `/api/v1/lessons/{lessonID}/workflow` | С | Преподаватель активной собственной связи |
| core | PATCH | `/api/v1/telegram/applications/{applicationID}` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | PATCH | `/api/v1/telegram/lessons/{lessonID}/workflow` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | PATCH | `/api/v1/telegram/payments/{paymentID}` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | PATCH | `/api/v1/tutor-applications/{applicationID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/account/deletion-request` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/assignments` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | POST | `/api/v1/assignments/material` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | POST | `/api/v1/assignments/{assignmentID}/grade` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | POST | `/api/v1/assignments/{assignmentID}/learning-attempt` | С | Допущенный ученик, собственное назначение |
| core | POST | `/api/v1/assignments/{assignmentID}/repeat` | С | Допущенный ученик, собственное назначение |
| core | POST | `/api/v1/assignments/{assignmentID}/submit` | С | Допущенный ученик, собственное назначение |
| core | POST | `/api/v1/auth/forgot-password` | О | Публичный запрос с одинаковым ответом |
| core | POST | `/api/v1/auth/login` | О | Проверка учётных данных |
| core | POST | `/api/v1/auth/logout` | И | Собственный аккаунт |
| core | POST | `/api/v1/auth/register` | О | Создаётся только роль ученика |
| core | POST | `/api/v1/auth/reset-password` | О | Одноразовый действующий токен |
| core | POST | `/api/v1/auth/tutor-invitations/accept` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/auth/verification-email` | И | Собственный аккаунт |
| core | POST | `/api/v1/auth/verify-email` | И | Собственный аккаунт |
| core | POST | `/api/v1/bank-collections` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/bank-collections/{collectionID}/assign` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/catalog/courses` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/archive` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/lessons` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/topics` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/archive` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/exercises` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/exercises/{exerciseID}/attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/complete` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/exercises/{exerciseID}/hints` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/navigate` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/shares` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/shares/{shareID}/revoke` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{lessonID}/pdf-review` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/shared-lessons/{shareID}/copy` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/topics/{topicID}/archive` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/topics/{topicID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/exam-specifications` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/exam-specifications/{specID}/archive` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/exam-specifications/{specID}/publish` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/exercise-bank` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/exercise-sets` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/family/children/{studentID}/read` | С | Активное разрешение на конкретного ребёнка |
| core | POST | `/api/v1/family/invitations` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/invitations/accept` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/invitations/preview` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/links/{linkID}/confirm` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/links/{linkID}/revoke` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/notes` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/notes/{noteID}/withdraw` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/family/relations/{relationID}/payments` | С | Родитель, отправивший чек, либо преподаватель активной связи. Решение принимает преподаватель |
| core | POST | `/api/v1/family/students/{studentID}/requests` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/html-lessons` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/archive` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/assign` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/convert` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/preview` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | POST | `/api/v1/html-lessons/{htmlID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/versions` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/invitations` | С | Создаёт преподаватель, принимает приглашённый ученик |
| core | POST | `/api/v1/invitations/{token}/accept` | С | Создаёт преподаватель, принимает приглашённый ученик |
| core | POST | `/api/v1/learning-analytics/{studentID}/repeat` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | POST | `/api/v1/learning-review-sessions` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | POST | `/api/v1/lessons` | С | Преподаватель активной собственной связи |
| core | POST | `/api/v1/messages/conversations/{conversationID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/messages/conversations/{conversationID}/files` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/messages/conversations/{conversationID}/read` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/notifications/mark-all-read` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/notifications/{notificationID}/read` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/pdf-imports` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/pdf-imports/{pdfID}/figures` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/pdf-imports/{pdfID}/lessons` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/profile` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/study-sessions` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | POST | `/api/v1/tutor-applications` | О | Согласие, разрешённый Origin и лимиты |
| core | POST | `/api/v1/tutor-planner/calendar` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/catalog/courses/{courseID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}/attempts/{attemptID}/review` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}/exercises/{exerciseID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/topics/{topicID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/exercise-sets/{setID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/learning-rewards/{studentID}/preference` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | PUT | `/api/v1/pdf-imports/{pdfID}/pages/{page}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/teaching-preferences` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/telegram/planner` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| core | PUT | `/api/v1/tutor-planner` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| html-preview | GET | `/view/{token}` | П | Отдельный origin, срок действия и повторная проверка версии и аккаунта |
