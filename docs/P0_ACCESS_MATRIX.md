# Матрица доступа HTTP

Маршруты сверяются с обработчиками на публичном API, приватном API ботов и отдельном origin HTML-превью. Родитель использует аккаунт ученика с активным разрешением на конкретного ребёнка. Поведенческие сценарии покрывают регрессионные тесты соответствующих ресурсов.

| Код | Гость | Преподаватель | Ученик | Родитель | Администратор | Почта не подтверждена | Сеанс отозван |
| --- | --- | --- | --- | --- | --- | --- | --- |
| О | По условию | По условию | По условию | По условию | По условию | По условию | Только как гость |
| С | 401 | По ресурсу | По ресурсу | Собственный аккаунт плюс явный семейный доступ | Только явно разрешённая политика | 403 | 401 |
| И | 401 | Свой аккаунт | Свой аккаунт | Свой аккаунт | Свой аккаунт | Свой аккаунт | 401 |
| М | 401 | Свой сеанс | 403 | 403 | Свой сеанс | 403 | 401 |
| Ф | 401 | Связь по ACL | Через семейное разрешение | Через семейное разрешение | По семейному разрешению, если оно есть | 403 | 401 |
| Т | 401 без секрета | Настроенный подтверждённый преподаватель через доверенный бот | Запрет | Запрет | Запрет | 403 | Веб-сеанс не используется |
| ТП | 401 без секрета | Через бота занятий и ДЗ | Через бота занятий и ДЗ | Через бота занятий и ДЗ | Через бота занятий и ДЗ | Только резервирование ссылки | Веб-сеанс проверяется при подтверждении |
| ТЗ | Через доверенный бот | Через доверенный бот | Через доверенный бот | Через доверенный бот | Через доверенный бот | Через доверенный бот | Веб-сеанс не используется |
| ТК | 401 без секрета, 404 для меню без привязки | Меню по правам, команды владельца после подтверждения MFA | Меню активной учебной связи | Меню и отправка чека по активной семейной связи | По подтверждённой связи | Закрыто | Веб-сеанс проверяется при подтверждении привязки |
| П | По токену и действующему выдавшему сеансу | По исходному ACL | По исходному ACL | По исходному ACL | По исходному ACL | 404 при включённой проверке | 404 |

OPTIONS обрабатывается CORS middleware без выдачи данных. Семейная связь не выдаёт право читать личную переписку, закрытые ответы и обычный API ребёнка. После отзыва связи блокируются ресурсы, использующие эту связь. У опубликованного материала может быть самостоятельное основание доступа.

Маршруты `bot-internal` доступны на приватном listener. Каждый бот использует свой ключ. Для финансовых операций `Ф` требуется повторное подтверждение личности в текущем веб-сеансе. MFA для преподавателей и администраторов учитывается при проверке сеанса в зависимости от состояния настройки и режима миграции.

Публичные страницы и формы не содержат проекций кабинетов.

## Инвентарь

Сверка с маршрутизатором выполняется командой sh scripts/check-access-inventory.sh.

| Поверхность | Метод | Маршрут | Допуск | Условие ресурса |
| --- | --- | --- | --- | --- |
| core | DELETE | `/api/v1/auth/sessions/others` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | DELETE | `/api/v1/auth/sessions/{sessionID}` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | DELETE | `/api/v1/exercise-sets/{setID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | DELETE | `/api/v1/me/telegram` | С | Отвязка собственного аккаунта |
| core | DELETE | `/api/v1/me/telegram/link/{requestID}` | С | Отмена своего запроса на привязку |
| core | DELETE | `/api/v1/me/vk` | С | Отвязка собственного аккаунта ВК |
| core | DELETE | `/api/v1/me/vk/link/{requestID}` | С | Отмена своего запроса на привязку ВК |
| core | DELETE | `/api/v1/messages/conversations/{conversationID}/files/{fileID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/account/deletion-request` | С | Запрос текущего аккаунта |
| core | GET | `/api/v1/account/export-profile` | С | Свои записи по текущим ACL. Метаданные собственных чеков требуют подтверждённого сеанса оплаты |
| core | GET | `/api/v1/assignments` | С | Преподаватель собственного назначения или связи. Ученику доступны задания по ACL после публикации |
| core | GET | `/api/v1/assignments/{assignmentID}` | С | История текстового задания по ACL. Ученику задание доступно после публикации. Для связанных учебных материалов требуется активная связь |
| core | GET | `/api/v1/assignments/{assignmentID}/file-homework` | С | Назначенный преподаватель и ученик с активной связью. Ключи только в итогах сданного теста. Черновики видны их авторам |
| core | GET | `/api/v1/assignments/{assignmentID}/file-homework/files/{fileID}` | С | Назначенный преподаватель и ученик с активной связью. Вложения черновика сдачи доступны только ученику |
| core | GET | `/api/v1/homework-templates` | С | Преподаватель читает только собственные варианты |
| core | GET | `/api/v1/homework-templates/{templateID}` | С | Преподаватель читает версии только собственного варианта |
| core | GET | `/api/v1/homework-templates/{templateID}/files/{fileID}` | С | Преподаватель скачивает или просматривает файл только собственного варианта |
| core | GET | `/api/v1/assignments/{assignmentID}/files/{fileID}` | С | Участник собственного активного назначения и связи. Ученику вложения доступны после публикации задания |
| core | GET | `/api/v1/assignments/{assignmentID}/learning-results` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | GET | `/api/v1/auth/sessions` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/bank-collections` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/bank-collections/{collectionID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/calendar/lessons` | С | История доступна участникам и администратору в пределах организации |
| core | GET | `/api/v1/catalog/structure` | С | Учётная запись с доступом к курсу, только видимые темы |
| core | GET | `/api/v1/catalog/courses` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/courses/{courseID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/courses/{courseID}/topics` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/answer-keys` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/attempts` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/answers` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/exercises/{exerciseID}/solution` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/versions` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/catalog/lessons/{learningLessonID}/versions/{number}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/catalog/lessons/{lessonID}/pdf-source` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | GET | `/api/v1/dashboard` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/exam-specifications` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank/facets` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-bank/{bankID}/answer-key` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/exercise-sets` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/family/children/{studentID}` | С | Активное разрешение на конкретного ребёнка |
| core | GET | `/api/v1/family/links` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | GET | `/api/v1/family/payments/pending` | Ф | Преподаватель своих активных связей |
| core | GET | `/api/v1/family/payments/{paymentID}/receipt` | Ф | Преподаватель активной связи или родитель, отправивший чек, с действующим семейным доступом |
| core | GET | `/api/v1/family/relations/{relationID}/payments` | Ф | Плательщик видит свои чеки, преподаватель видит чеки активной связи |
| core | GET | `/api/v1/family/students/{studentID}/billing` | Ф | Свой баланс ученика, преподаватель или подключённый родитель |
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
| core | GET | `/api/v1/lessons/{lessonID}/workflow` | С | Преподаватель активной собственной связи |
| core | GET | `/api/v1/me` | И | Собственный аккаунт |
| core | GET | `/api/v1/me/telegram` | С | Привязка и категории своего аккаунта |
| core | GET | `/api/v1/me/vk` | С | Привязка ВК и категории своего аккаунта |
| core | PUT | `/api/v1/family/payments/{paymentID}/refund-resolution` | С | Только преподаватель активной учебной связи после повторного подтверждения пароля. |
| core | GET | `/api/v1/pages/messages` | С | Только текущий участник активной связи. Выбранный диалог проверяется отдельно от списка. |
| core | GET | `/api/v1/messages/conversations` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/assignments/{assignmentID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/context` | С | Участник активной связи. Только календарь, задание и прикреплённые файлы этой пары |
| core | GET | `/api/v1/messages/conversations/{conversationID}/files/{fileID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/messages/conversations/{conversationID}/references` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | GET | `/api/v1/notifications` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/pdf-assets/{assetID}` | С | Доступная публикация, назначение, собственная версия или явный grant |
| core | GET | `/api/v1/pdf-imports` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/pdf-imports/{pdfID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/pdf-imports/{pdfID}/source` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/relations` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | GET | `/api/v1/study-reviews` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/study-sessions` | С | Собственные попытки ученика, выборка по действующему доступу |
| core | GET | `/api/v1/study-sessions/{sessionID}` | С | Своя закреплённая попытка. Досрочная выдача проверки экзамена закрыта |
| core | GET | `/api/v1/teaching-preferences` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/tutor-applications` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/api/v1/tutor-applications/notice` | О | Публичная редакция условий и режим приёма без адресов и идентификаторов |
| core | GET | `/api/v1/tutor-planner` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | GET | `/healthz` | О | Доступность процесса |
| core | GET | `/metrics` | О | Внутренняя сеть Compose |
| core | GET | `/readyz` | О | Доступность PostgreSQL |
| core | PATCH | `/api/v1/family/payments/{paymentID}` | Ф | Решение принимает только преподаватель активной связи |
| core | PATCH | `/api/v1/messages/conversations/{conversationID}/preferences` | С | Участник меняет только свои уведомления диалога |
| core | PATCH | `/api/v1/family/relations/{relationID}/billing` | Ф | Настройки меняет преподаватель активной связи по актуальной версии |
| core | PATCH | `/api/v1/lessons/{lessonID}/workflow` | С | Преподаватель активной собственной связи |
| core | PATCH | `/api/v1/tutor-applications/{applicationID}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/account/deletion-request` | С | Подтверждённый идемпотентный запрос от текущего аккаунта |
| core | POST | `/api/v1/assignments` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | POST | `/api/v1/assignments/material` | С | Преподаватель собственного назначения или связи. Чтение доступно участникам по ACL |
| core | POST | `/api/v1/assignments/{assignmentID}/file-homework/draft` | С | Назначенный ученик с активной связью и актуальной ревизией |
| core | POST | `/api/v1/assignments/{assignmentID}/file-homework/submit` | С | Назначенный ученик с активной связью и актуальной ревизией сдачи |
| core | POST | `/api/v1/assignments/{assignmentID}/file-homework/report` | С | Назначенный преподаватель с активной связью и актуальной ревизией отчёта |
| core | POST | `/api/v1/homework-templates/{templateID}` | С | Преподаватель создаёт или сохраняет новую версию собственного варианта |
| core | POST | `/api/v1/homework-templates/{templateID}/copy` | С | Преподаватель копирует собственный вариант |
| core | POST | `/api/v1/homework-templates/{templateID}/issue` | С | Преподаватель назначает собственный вариант ученикам с действующей связью |
| core | POST | `/api/v1/assignments/{assignmentID}/grade` | С | Преподаватель своего назначения с активной связью. Администратор по ACL текстовых заданий с активной связью |
| core | POST | `/api/v1/assignments/{assignmentID}/learning-attempt` | С | Ученик своего опубликованного назначения с активной связью |
| core | POST | `/api/v1/assignments/{assignmentID}/repeat` | С | Преподаватель повторяет собственное интерактивное задание для ученика с активной связью |
| core | POST | `/api/v1/assignments/{assignmentID}/submit` | С | Ученик своего открытого текстового задания с активной связью |
| core | POST | `/api/v1/auth/forgot-password` | О | Общий ответ для известных и неизвестных адресов. Обработка письма в очереди |
| core | POST | `/api/v1/auth/login` | О | Пароль, задержка по аккаунту и TOTP для настроенной MFA |
| core | POST | `/api/v1/auth/logout` | И | Собственный аккаунт |
| core | POST | `/api/v1/auth/mfa/confirm` | М | Настройка в том же сеансе и действующий TOTP |
| core | POST | `/api/v1/auth/mfa/enroll` | М | Подтверждённая почта и повторная проверка пароля |
| core | POST | `/api/v1/auth/register` | О | Создаётся только роль ученика |
| core | POST | `/api/v1/auth/reset-password` | О | Одноразовый действующий токен |
| core | POST | `/api/v1/auth/tutor-invitations/accept` | С | Совпадающая подтверждённая почта и приглашение владельца. При повышении роли выдаётся новый сеанс, прежние отзываются |
| core | POST | `/api/v1/auth/verification-email` | И | Письмо своему аккаунту ставится в очередь с отдельными лимитами |
| core | POST | `/api/v1/auth/verify-email` | И | Собственный аккаунт |
| core | POST | `/api/v1/bank-collections` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/bank-collections/{collectionID}/assign` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/catalog/courses` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/lessons` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/courses/{courseID}/topics` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/exercises` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/exercises/{exerciseID}/attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/complete` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/exercises/{exerciseID}/hints` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/learning-attempts/{learningID}/navigate` | С | Собственное прохождение и закреплённая версия. Решение и подсказки зависят от состояния |
| core | POST | `/api/v1/catalog/lessons/{learningLessonID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/catalog/lessons/{lessonID}/pdf-review` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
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
| core | POST | `/api/v1/family/billing/reauthenticate` | С | Повторная проверка пароля для финансовых операций в активном веб-сеансе |
| core | POST | `/api/v1/family/relations/{relationID}/payments` | Ф | Родитель с активным доступом или сам ученик с разрешённой самооплатой |
| core | POST | `/api/v1/family/students/{studentID}/requests` | С | Участник семейной связи или преподаватель конкретной активной связи, с учётом состояния приглашения и авторства |
| core | POST | `/api/v1/html-lessons` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/archive` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/assign` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/convert` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/preview` | С | Действующая cookie-сессия и право на конкретную версию урока или назначение |
| core | POST | `/api/v1/html-lessons/{htmlID}/publish` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/html-lessons/{htmlID}/versions` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | POST | `/api/v1/invitations` | С | Создаёт преподаватель, принимает приглашённый ученик |
| core | POST | `/api/v1/invitations/{token}/accept` | С | Создаёт преподаватель, принимает приглашённый ученик |
| core | POST | `/api/v1/learning-analytics/{studentID}/repeat` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | POST | `/api/v1/learning-review-sessions` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | POST | `/api/v1/lessons` | С | Преподаватель активной собственной связи |
| core | POST | `/api/v1/me/telegram/link` | С | Одноразовая ссылка своего аккаунта с лимитом создания |
| core | POST | `/api/v1/me/telegram/link/{requestID}/confirm` | С | Подтверждение своего действующего запроса после резервирования |
| core | POST | `/api/v1/me/vk/link` | С | Одноразовая ссылка своего аккаунта с лимитом создания |
| core | POST | `/api/v1/me/vk/link/{requestID}/confirm` | С | Подтверждение своего запроса после проверки личного чата в ВК |
| core | POST | `/api/v1/messages/conversations/{conversationID}` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/messages/conversations/{conversationID}/files` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/messages/conversations/{conversationID}/read` | С | Участник активного диалога. Вложения и ссылки проверяются отдельно |
| core | POST | `/api/v1/messages/conversations/{conversationID}/search` | С | Поиск только для участника активного диалога |
| core | POST | `/api/v1/notifications/mark-all-read` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/notifications/{notificationID}/read` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/pdf-imports` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/pdf-imports/{pdfID}/figures` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/pdf-imports/{pdfID}/lessons` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | POST | `/api/v1/profile` | С | Собственный аккаунт и разрешённые записи. Выдача роли — только по приглашению владельца |
| core | POST | `/api/v1/relations/{relationID}/end` | С | Только преподаватель или ученик своей связи. Идемпотентный переход в ended и запись в аудит |
| core | POST | `/api/v1/study-sessions` | С | Ученик с доступом к спецификации. Вариант экзамена выбирает сервер |
| core | POST | `/api/v1/tutor-applications` | О | Согласие, разрешённый Origin и лимиты |
| core | POST | `/api/v1/tutor-planner/calendar` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}/attempts/{attemptID}/review` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/catalog/lessons/{learningLessonID}/exercises/{exerciseID}` | С | Право преподавателя на конкретный ресурс, версию или закрытые данные |
| core | PUT | `/api/v1/learning-rewards/{studentID}/preference` | С | Собственный результат или разрешённая связь преподавателя. Доступ зависит от состояния |
| core | PUT | `/api/v1/me/telegram/preferences` | С | Категории своего аккаунта |
| core | PUT | `/api/v1/me/vk/preferences` | С | Категории уведомлений ВК своего аккаунта |
| core | PUT | `/api/v1/pdf-imports/{pdfID}/pages/{page}` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/teaching-preferences` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| core | PUT | `/api/v1/tutor-planner` | С | Преподаватель и собственный либо отдельно разрешённый ресурс |
| bot-internal | GET | `/api/v1/internal/telegram/applications` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | GET | `/api/v1/internal/telegram/calendar/lessons` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | GET | `/api/v1/internal/telegram/lessons/{lessonID}/workflow` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | GET | `/api/v1/internal/telegram/planner` | Т | Имена и идентификаторы карточек настроенного преподавателя |
| bot-internal | GET | `/api/v1/internal/telegram/portal/menu` | ТК | Права текущего аккаунта по привязке к личному чату |
| bot-internal | GET | `/api/v1/internal/telegram/portal/receipt-targets` | ТК | Активные связи с положительным тарифом для родителя |
| bot-internal | GET | `/api/v1/internal/telegram/portal/records` | ТК | Календарь и ДЗ по правам сайта, семейные карточки по активному разрешению, ученики и рабочий план преподавателя после MFA |
| bot-internal | GET | `/api/v1/internal/telegram/reminders` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | GET | `/api/v1/internal/telegram/students` | Т | Активные связи настроенного преподавателя в его организации |
| bot-internal | PATCH | `/api/v1/internal/telegram/applications/{applicationID}` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | PATCH | `/api/v1/internal/telegram/lessons/{lessonID}/workflow` | Т | Секрет, ID личного чата и право на ресурс преподавателя |
| bot-internal | POST | `/api/v1/internal/learning-telegram/link` | ТП | Отдельный секрет, совпадающие ID личного чата и отправителя, действующий код и лимиты |
| bot-internal | POST | `/api/v1/internal/learning-vk/link/redeem` | ТП | Отдельный секрет ВК, совпадающие ID личного чата и отправителя, действующий код и лимиты |
| bot-internal | POST | `/api/v1/internal/telegram/applications` | ТЗ | Секрет бота, ID личного чата заявителя, согласие, ключ идемпотентности и лимиты. Ответ подтверждает приём заявки |
| bot-internal | POST | `/api/v1/internal/telegram/invitations` | Т | Приглашение ученика по email от настроенного преподавателя |
| bot-internal | POST | `/api/v1/internal/telegram/planner/students` | Т | Добавление карточки в собственный план с проверкой ревизии |
| bot-internal | POST | `/api/v1/internal/telegram/portal/receipt` | ТК | Свой черновик, повторная проверка семейной связи и идемпотентная отправка в очередь оплаты |
| html-preview | GET | `/view/{token}` | П | Отдельный origin, срок до пяти минут. Каждый запрос проверяет выдавший сеанс и право на версию урока |

## Сценарии допуска и отзыва

| Класс действий | Владелец и разрешённые действия | Запрет и отзыв | Проверка |
| --- | --- | --- | --- |
| Карточки, контакты, календарь | Владелец плана меняет карточку. Участники активной связи читают своё расписание | Соседний преподаватель, другая организация, бывший участник. При отказе проверяются карточки, расписание и список | `TestTeachingIsolationPostgres`, `TestTeachingRelationEndPostgres`, `TestPlannerCalendarPostgres` |
| Материалы, задания и попытки | Автор управляет черновиком. Назначенный ученик читает закреплённую версию и пишет свою попытку | Закрытые авторские данные, чужие ответы и материалы завершённой связи защищены. Публичный материал использует отдельное условие | `TestLearningCatalogPostgres`, `TestStudySessionsPostgres`, `TestTeachingRelationEndPostgres` |
| Диалоги, файлы и уведомления | Участники активной связи читают свой диалог, автор отправляет сообщение, адресат управляет своими уведомлениями | Гость, чужая организация, чужой диалог и отозванная связь. Старая ссылка на файл снова проходит проверку | `TestHTTPAuthorizationPostgres`, `TestChatAttachmentsPostgres`, `TestAccountExportPostgres`, `TestMessageReadsPostgres` |
| Семейный отчёт | Взрослый с явным действующим разрешением читает разрешённый раздел. Ученик управляет выдачей и отзывом | Второй взрослый без разрешения, бывший допуск, запрос личного чата и скрытых заметок | `TestFamilyAccessPostgres`, `TestAccountExportPostgres` |
| Чеки и оплатa | Загрузивший взрослый и преподаватель этой связи подтверждают пароль для чувствительных операций. Решение принимает преподаватель | Второй взрослый, чужой преподаватель, истёкшее подтверждение и закончившаяся связь | `TestAccountExportPostgres`, `TestWebBillingReauthenticationAndBotRemindersPostgres`, `TestFamilyPaymentTelegramAlertPostgres` |
| Заявки | Гость подаёт заявку с действующей редакцией. Подтверждённый настроенный владелец видит её в кабинете. Бот учитывает режим чтения и записи | Устаревшая редакция для нового ключа, подмена получателя, чужой чат, изменение при режиме только чтения, раскрытие контакта при режиме сигнала | `TestTutorApplicationDelivery`, `TestTelegramApplicationSubmissionSharesInboxAndNotificationPostgres` |

Матрица пока не содержит полного перекрёстного набора всех ролей, организаций и полей для каждого списка. В частности, отдельный прогон всех счётчиков и подсказок под одной общей фикстурой остаётся открытым.
| core | GET | `/api/v1/messages/guardian-contacts` | С | Только отдельно разрешённые пары преподавателя и родителя |
| core | POST | `/api/v1/messages/guardian-contacts/{grantID}` | С | Создание одного диалога по действующему разрешению пары |
| core | GET | `/api/v1/family/refund-requests` | С | Преподаватель с подтверждённым платёжным доступом для своих активных связей |
| core | POST | `/api/v1/family/payments/{paymentID}/refund-request` | С | Фактический плательщик подтверждённой оплаты с действующим семейным и платёжным доступом |
