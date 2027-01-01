# Мониторинг «Репет»

`prometheus.example.yml` и `alerts.yml` предназначены для отдельного приватного коллектора. Настройте реальные имена целей и доставку оповещений на тестовый адрес, прежде чем включать их для пользователей. Публичный Caddy не публикует metrics-порт.

- Частота и доля ошибок HTTP рассчитываются по `repet_http_requests_total`.
- P50, P95 и P99 рассчитываются функцией `histogram_quantile` с `0.50`, `0.95` или `0.99` по `sum by (le) (rate(repet_http_request_duration_seconds_bucket[5m]))`.
- `repet_postgres_up`, количество соединений, занятые подключения и `repet_postgres_xact_rollbacks_total` показывают состояние БД. Откат не всегда означает ошибку базы.
- `repet_pdf_imports` показывает очередь, обработку и накопившиеся ошибки, `repet_email_errors_total` — ошибки SMTP, `repet_rate_limited_total` — ответы лимитера по операциям.
- CPU и RAM хоста собираются host exporter по `node_cpu_seconds_total` и `node_memory_MemAvailable_bytes`. `node_filesystem_avail_bytes` измеряет свободное место. Для внешней доступности добавьте отдельный HTTPS-пробник Caddy с целевого наблюдателя.

В метках нет email, идентификаторов пользователей или текстов ошибок. Пример алертов проверяйте `promtool check rules alerts.yml` и локальными синтетическими сбоями.

## Подготовленные конфигурации

Слой `infrastructure/monitoring/compose.yml` объединяется после `compose.prod.yml`. Prometheus, Alertmanager и Node Exporter используют закрытые сети. Grafana доступна на `127.0.0.1:3300` через туннель оператора. Перед запуском владелец задаёт файлы `grafana_admin_password` и `owner_webhook` в `SECRETS_DIR`, с доступом соответствующего сервиса. Node Exporter ожидает Linux и монтирует корень хоста read-only. Интерфейсы и точки монтирования сверяются на целевом Linux. Docker Desktop измеряет контейнерную среду VM.

`docker compose -f compose.prod.yml -f infrastructure/monitoring/compose.yml config -q` проверяет объединение. `promtool check config prometheus.example.yml`, `promtool test rules alerts.test.yml` и `amtool check-config alertmanager.yml` проверяют локальные правила. Эксплуатационная цепочка требует отдельного тестового webhook и контрольной проверки доставки.

Слой `compose.telemetry.yml` опционально включает Tempo, Loki и Alloy. У него свои лимиты памяти, локальные volumes и retention 48/72 часа для trace/log. Проверьте достаточность диска и тестовый рост до включения. Для Loki выделите приватный каталог в `REPET_OBSERVABILITY_LOG_DIR` и настройте ротацию. Операторский процесс подаёт только журнал API и пропускает его через фильтр. Alloy хвостит `api.jsonl` из этого каталога без доступа к Docker socket.

```sh
umask 077
docker compose -f compose.prod.yml logs -f --no-color --no-log-prefix --tail 0 api \
  | jq --unbuffered -Rc -f infrastructure/monitoring/log-filter.jq >> "$REPET_OBSERVABILITY_LOG_DIR/api.jsonl"
```

Ротируйте вывод с перезапуском процесса перенаправления. Только фиксированное имя сервиса становится меткой Loki. В Grafana для поиска trace ID используйте Explore и Tempo. [SLI и инструкции](../../docs/P1_OBSERVABILITY.md)

`RepetChatErrors` считает ошибки 5xx по шаблонам маршрутов чата. `RepetTelegramDeliveryFailures` проверяет рост окончательных ошибок доставки. Метки содержат только шаблон маршрута, HTTP-метод и класс статуса. Для проверки правил используйте `promtool test rules alerts.test.yml` в этом каталоге.
