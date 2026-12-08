def text_matching(pattern):
  if type == "string" and test(pattern) then . else null end;

def integer_matching(minimum; maximum):
  if type == "number" and floor == . and . >= minimum and . <= maximum then . else null end;

fromjson?
| objects
| select(.msg == "http_request")
| {
    time: (.time | text_matching("^[0-9TtZz:.+-]{20,40}$")),
    level: "INFO",
    msg: "http_request",
    request_id: (.request_id | text_matching("^[A-Z2-7]{26,64}$")),
    method: (.method | text_matching("^(GET|HEAD|OPTIONS|POST|PUT|PATCH|DELETE)$")),
    path: (.path | text_matching("^(/[A-Za-z0-9_{}./-]{0,160}|\\[unmatched\\])$")),
    status: (.status | integer_matching(100; 599)),
    duration_ms: (.duration_ms | integer_matching(0; 86400000)),
    trace_id: (.trace_id | text_matching("^[a-f0-9]{32}$"))
  }
| with_entries(select(.value != null))
