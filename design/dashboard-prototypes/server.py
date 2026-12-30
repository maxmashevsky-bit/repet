#!/usr/bin/env python3
"""Run the three dashboard prototypes with a shared, local event and file store."""

import argparse
from contextlib import contextmanager
from datetime import date
import json
from http import HTTPStatus
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import re
import sqlite3
from threading import Timer
from urllib.parse import parse_qs, quote, unquote, urlsplit
from uuid import uuid4
import webbrowser


ROOT = Path(__file__).resolve().parent
DEFAULT_STORE = ROOT.parent.parent / ".data" / "dashboard-demo.sqlite3"
MAX_EVENT_BYTES = 256 * 1024
MAX_FILE_BYTES = 10 * 1024 * 1024
ID = re.compile(r"^[a-zA-Z0-9-]{12,80}$")
STATIC = {
    "/teacher.html", "/parent.html", "/student.html", "/dashboard.css", "/dashboard.js",
    "/dashboard-bridge.js", "/dashboard-sync.js", "/teacher-sync.js", "/student.css", "/student.js",
    "/fonts/Manrope-Variable.ttf", "/fonts/Manrope-OFL.txt",
    "/teacher-preview.png", "/parent-preview.png",
}
EVENT_SOURCES = {
    "application.created": {"parent"}, "application.decided": {"teacher"},
    "payment.submitted": {"parent"}, "payment.decided": {"teacher"},
    "chat.message": {"teacher", "parent", "student"},
    "assignment.created": {"teacher"}, "assignment.submitted": {"student"}, "assignment.reviewed": {"teacher"},
    "lesson.updated": {"teacher"}, "schedule.requested": {"parent", "student"},
    "schedule.decided": {"teacher"}, "schedule.confirmed": {"parent", "student"},
}


def event_view(event, role, scope):
    data = event["data"]
    child = data.get("childId")
    kind = event["type"]
    if role == "teacher":
        return event
    if role == "student":
        if child == "ivan" and (kind.startswith(("assignment.", "lesson.", "schedule."))
                                or (kind == "chat.message" and data.get("thread") == "student")):
            if kind == "schedule.requested" and event["source"] == "parent":
                return {**event, "data": {key: value for key, value in data.items() if key not in {"reason", "text"}}}
            return event
        return None
    if kind.startswith("application."):
        email = "d.orlov@example.ru" if scope == "orlov" else "elena@example.ru"
        return event if data.get("parentEmail") == email else None
    if (child == "ivan") != (scope == "orlov") or not child:
        return None
    if kind == "chat.message" and data.get("thread") == "student":
        return None
    if kind == "assignment.submitted":
        return {**event, "data": {key: data[key] for key in ("childId", "assignmentId") if key in data}}
    if kind == "assignment.created":
        return {**event, "data": {key: data[key] for key in
                ("childId", "assignmentId", "title", "subject", "type", "dueISO", "dueTime") if key in data}}
    if kind == "schedule.requested" and event["source"] == "student":
        return {**event, "data": {key: value for key, value in data.items() if key not in {"reason", "text"}}}
    return event


def validate_event_data(event):
    data, kind, source = event["data"], event["type"], event["source"]

    def require_text(key, limit=200):
        value = data.get(key)
        if not isinstance(value, str) or not 0 < len(value.strip()) <= limit:
            raise ValueError("Проверьте поля отправляемой формы.")

    def check_date(value):
        if not isinstance(value, str) or not re.fullmatch(r"\d{4}-\d{2}-\d{2}", value):
            raise ValueError("Проверьте дату.")
        date.fromisoformat(value)

    def check_time(value):
        if not isinstance(value, str) or not re.fullmatch(r"(?:[01]\d|2[0-3]):[0-5]\d", value):
            raise ValueError("Проверьте время.")

    if not kind.startswith("application."):
        require_text("childId", 90)
    if source == "student" and data["childId"] != "ivan":
        raise ValueError("Этот ученик недоступен в макете.")
    if kind == "chat.message":
        if data.get("thread", "parent") not in {"student", "parent"}:
            raise ValueError("Неизвестный диалог.")
        if source == "student" and (data.get("thread") != "student" or data.get("teacherId") not in {"physics", "math"}):
            raise ValueError("Этот диалог не подключён.")
        if not data.get("files"):
            require_text("text", 5000)
    if kind.startswith("assignment."):
        require_text("assignmentId", 90)
    if kind == "assignment.created":
        require_text("title")
        require_text("condition", 10000)
        require_text("subject")
        check_date(data.get("dueISO"))
        check_time(data.get("dueTime"))
        if data.get("type") not in {"homework", "exam"}:
            raise ValueError("Неизвестный вид задания.")
    if kind == "assignment.submitted" and not data.get("files"):
        require_text("answer", 10000)
    if kind == "assignment.reviewed":
        require_text("comment", 10000)
        if data.get("status") not in {"checked", "revision"}:
            raise ValueError("Неизвестный результат проверки.")
        if data["status"] == "checked":
            score, maximum = data.get("score"), data.get("maxScore")
            if type(score) not in {int, float} or type(maximum) not in {int, float} or not 0 <= score <= maximum <= 10000 or maximum == 0:
                raise ValueError("Проверьте итоговые баллы.")
    if kind.startswith("schedule."):
        require_text("requestId", 90)
        if kind == "schedule.requested" and data.get("kind") == "reschedule":
            require_text("lessonId", 90)
            if data.get("preferredDate"):
                check_date(data["preferredDate"])
        if kind in {"schedule.decided", "schedule.confirmed"}:
            allowed = {"proposed", "declined"} if kind == "schedule.decided" else {"confirmed", "declined"}
            if data.get("status") not in allowed:
                raise ValueError("Неизвестный статус переноса.")
            if data["status"] != "declined":
                check_date(data.get("date"))
                check_time(data.get("time"))
    if kind.startswith("application."):
        require_text("applicationId", 80)
        require_text("parentEmail")
        if not ID.fullmatch(data["applicationId"]):
            raise ValueError("Некорректный номер заявки.")
        if kind == "application.created":
            require_text("studentName", 80)
            require_text("grade", 30)
            require_text("subject", 60)
            require_text("parent", 80)
            if not isinstance(data.get("goal", ""), str) or len(data.get("goal", "")) > 600:
                raise ValueError("Проверьте комментарий к заявке.")
        elif data.get("status") == "accepted":
            if data.get("childId") != "student-" + data["applicationId"]:
                raise ValueError("Профиль должен соответствовать заявке.")
        elif data.get("status") != "declined":
            raise ValueError("Неизвестный результат проверки заявки.")
    if kind.startswith("payment."):
        require_text("paymentId", 80)
        if kind == "payment.submitted":
            date.fromisoformat(event["at"][:10])
            file = data.get("file")
            if (
                type(data.get("lessons")) is not int or data["lessons"] not in (1, 2, 4, 6, 8)
                or type(data.get("amount")) not in (int, float) or not 0 <= data["amount"] <= 1_000_000_000
                or not isinstance(file, dict) or not isinstance(file.get("name"), str)
                or not file["name"] or not isinstance(file.get("url"), str)
                or not re.fullmatch(r"/demo-api/files/[a-f0-9]{32}", file["url"])
            ):
                raise ValueError("Проверьте пакет занятий и приложенный чек.")
        elif data.get("status") == "rejected":
            require_text("reason", 1000)
        elif data.get("status") != "confirmed":
            raise ValueError("Неизвестный результат проверки чека.")
    if kind == "lesson.updated":
        lessons = data.get("lessons")
        if not isinstance(lessons, list) or not 1 <= len(lessons) <= 52:
            raise ValueError("Проверьте список занятий.")
        for lesson in lessons:
            if not isinstance(lesson, dict) or not all(isinstance(lesson.get(key), str) and lesson[key] for key in ("id", "date", "time", "title", "status")):
                raise ValueError("Проверьте данные занятия.")
            check_date(lesson["date"])
            check_time(lesson["time"])
            if type(lesson.get("duration")) is not int or not 1 <= lesson["duration"] <= 1440:
                raise ValueError("Проверьте длительность занятия.")
    if "files" in data:
        files = data["files"]
        if not isinstance(files, list) or len(files) > 5 or not all(
            isinstance(file, dict) and isinstance(file.get("name"), str) and
            isinstance(file.get("url"), str) and re.fullmatch(r"/demo-api/files/[a-f0-9]{32}", file["url"])
            for file in files
        ):
            raise ValueError("Некорректный список вложений.")


@contextmanager
def database(path):
    connection = sqlite3.connect(path, timeout=8)
    try:
        with connection:
            yield connection
    finally:
        connection.close()


def prepare_store(path):
    path.parent.mkdir(parents=True, exist_ok=True)
    with database(path) as connection:
        connection.execute("PRAGMA journal_mode=WAL")
        connection.executescript("""
            CREATE TABLE IF NOT EXISTS events (
                sequence INTEGER PRIMARY KEY,
                id TEXT NOT NULL UNIQUE,
                body TEXT NOT NULL
            );
            CREATE TABLE IF NOT EXISTS files (
                id TEXT PRIMARY KEY,
                name TEXT NOT NULL,
                content BLOB NOT NULL
            );
        """)


class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=ROOT, **kwargs)

    def end_headers(self):
        self.send_header("X-Content-Type-Options", "nosniff")
        super().end_headers()

    def local_host(self):
        host = self.headers.get("Host", "").lower()
        return host in {
            f"127.0.0.1:{self.server.server_port}",
            f"localhost:{self.server.server_port}",
        }

    def json_response(self, body, status=HTTPStatus.OK):
        encoded = json.dumps(body, ensure_ascii=False, separators=(",", ":")).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(encoded)

    def events(self, query):
        parameters = parse_qs(query)
        cursor = parameters.get("after", ["0"])[0]
        role = parameters.get("role", ["teacher"])[0]
        scope = parameters.get("scope", [""])[0]
        if role not in {"teacher", "parent", "student"}:
            self.json_response({"error": "Неизвестный кабинет."}, HTTPStatus.BAD_REQUEST)
            return
        if not cursor.isascii() or not cursor.isdecimal() or len(cursor) > 18:
            self.json_response({"error": "Некорректный номер события"}, HTTPStatus.BAD_REQUEST)
            return
        after = int(cursor)
        with database(self.server.store) as connection:
            rows = connection.execute(
                "SELECT sequence, body FROM events WHERE sequence > ? ORDER BY sequence LIMIT 500",
                (after,),
            ).fetchall()
        self.json_response({
            "events": [view for _, body in rows if (view := event_view(json.loads(body), role, scope)) is not None],
            "cursor": rows[-1][0] if rows else after,
            "hasMore": len(rows) == 500,
        })

    def download(self, file_id):
        with database(self.server.store) as connection:
            row = connection.execute("SELECT name, content FROM files WHERE id = ?", (file_id,)).fetchone()
        if not row:
            self.send_error(HTTPStatus.NOT_FOUND)
            return
        name, content = row
        self.send_response(HTTPStatus.OK)
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Content-Disposition", "attachment; filename*=UTF-8''" + quote(name, safe=""))
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(content)

    def serve(self):
        if not self.local_host():
            self.send_error(HTTPStatus.FORBIDDEN)
            return
        target = urlsplit(self.path)
        if target.path == "/":
            self.send_response(HTTPStatus.SEE_OTHER)
            self.send_header("Location", "/teacher.html")
            self.end_headers()
        elif target.path == "/demo-api/events":
            self.events(target.query)
        elif target.path.startswith("/demo-api/files/") and ID.fullmatch(target.path.split("/")[-1]):
            self.download(target.path.split("/")[-1])
        elif target.path in STATIC:
            if self.command == "HEAD":
                super().do_HEAD()
            else:
                super().do_GET()
        else:
            self.send_error(HTTPStatus.NOT_FOUND)

    do_GET = serve
    do_HEAD = serve

    def read_body(self, limit):
        length = int(self.headers.get("Content-Length", "-1"))
        if not 0 < length <= limit:
            raise ValueError("Превышен допустимый размер запроса или отсутствуют данные.")
        content = self.rfile.read(length)
        if len(content) != length:
            raise ValueError("Запрос получен не полностью.")
        return content

    def post_event(self):
        event = json.loads(self.read_body(MAX_EVENT_BYTES))
        if not (
            isinstance(event, dict)
            and isinstance(event.get("id"), str) and ID.fullmatch(event["id"])
            and isinstance(event.get("source"), str)
            and isinstance(event.get("type"), str) and event["source"] in EVENT_SOURCES.get(event["type"], ())
            and isinstance(event.get("data"), dict)
            and isinstance(event.get("at"), str) and len(event["at"]) <= 40
        ):
            raise ValueError("Некорректный формат события.")
        validate_event_data(event)
        body = json.dumps(event, ensure_ascii=False, separators=(",", ":"))
        with database(self.server.store) as connection:
            connection.execute("BEGIN IMMEDIATE")
            row = connection.execute("SELECT body FROM events WHERE id = ?", (event["id"],)).fetchone()
            if row:
                saved, = row
            else:
                self.check_transition(connection, event)
                connection.execute("INSERT INTO events (id, body) VALUES (?, ?)", (event["id"], body))
                saved = body
        if saved != body:
            self.json_response({"error": "Этот идентификатор уже используется."}, HTTPStatus.CONFLICT)
        else:
            self.json_response(event, HTTPStatus.CREATED)

    def check_transition(self, connection, event):
        kind, data = event["type"], event["data"]
        if kind.startswith(("application.", "payment.")):
            payment = kind.startswith("payment.")
            initial = "payment.submitted" if payment else "application.created"
            scope = "childId" if payment else "parentEmail"
            entity = "paymentId" if payment else "applicationId"
            previous = connection.execute("""
                SELECT json_extract(body, '$.type') FROM events
                WHERE json_extract(body, ?) = ? AND json_extract(body, ?) = ?
                  AND json_extract(body, '$.type') LIKE ?
                ORDER BY sequence DESC LIMIT 1
            """, ("$.data." + scope, data[scope], "$.data." + entity, data[entity], kind.split(".")[0] + ".%")).fetchone()
            expected = None if kind == initial else (initial,)
            if previous != expected:
                raise ValueError("Статус уже изменился. Откройте список заново.")
            return
        if data.get("childId") != "ivan":
            return
        if kind.startswith("schedule."):
            self.check_schedule_transition(connection, event)
            return
        if not kind.startswith("assignment."):
            return
        row = connection.execute("""
            SELECT body FROM events WHERE json_extract(body, '$.data.childId') = ?
              AND json_extract(body, '$.data.assignmentId') = ?
              AND json_extract(body, '$.type') LIKE 'assignment.%'
            ORDER BY sequence DESC LIMIT 1
        """, (data["childId"], data["assignmentId"])).fetchone()
        previous = json.loads(row[0]) if row else None
        if kind == "assignment.created":
            allowed = previous is None and data["assignmentId"] != "ivan-electricity"
        elif kind == "assignment.submitted":
            allowed = (previous is None and data["assignmentId"] == "ivan-electricity") or (
                previous and (previous["type"] == "assignment.created" or previous["data"].get("status") == "revision")
            )
        else:
            allowed = previous and previous["type"] == "assignment.submitted"
        if not allowed:
            raise ValueError("Статус работы уже изменился. Откройте её карточку заново.")

    def check_schedule_transition(self, connection, event):
        data = event["data"]
        rows = connection.execute("""
            SELECT body FROM events WHERE json_extract(body, '$.data.childId') = ?
              AND json_extract(body, '$.data.requestId') = ?
              AND json_extract(body, '$.type') LIKE 'schedule.%'
            ORDER BY sequence
        """, (data["childId"], data["requestId"])).fetchall()
        history = [json.loads(row[0]) for row in rows]
        if event["type"] == "schedule.requested":
            allowed = not history
        elif event["type"] == "schedule.decided":
            allowed = bool(history and history[-1]["type"] == "schedule.requested")
        else:
            latest = history[-1]["data"] if history else {}
            allowed = bool(
                history and history[-1]["type"] == "schedule.decided" and latest.get("status") == "proposed"
                and history[0]["source"] == event["source"]
                and (data["status"] == "declined" or (latest["date"], latest["time"]) == (data["date"], data["time"]))
            )
        if not allowed:
            raise ValueError("Запрос уже обработан. Проверьте его статус в календаре.")

    def post_file(self):
        name = unquote(self.headers.get("X-File-Name", ""), errors="strict")
        name = name.replace("\\", "/").rsplit("/", 1)[-1].strip()
        if not name or len(name) > 255 or any(ord(char) < 32 for char in name):
            raise ValueError("Некорректное имя файла.")
        content = self.read_body(MAX_FILE_BYTES)
        file_id = uuid4().hex
        with database(self.server.store) as connection:
            connection.execute("INSERT INTO files VALUES (?, ?, ?)", (file_id, name, content))
        self.json_response({
            "id": file_id,
            "name": name,
            "type": self.headers.get("Content-Type", "application/octet-stream"),
            "size": len(content),
            "url": f"/demo-api/files/{file_id}",
        }, HTTPStatus.CREATED)

    def do_POST(self):
        origin = self.headers.get("Origin")
        if not self.local_host() or origin != "http://" + self.headers.get("Host", ""):
            self.json_response({"error": "Откройте демо по локальному адресу."}, HTTPStatus.FORBIDDEN)
            return
        try:
            if self.path == "/demo-api/events":
                self.post_event()
            elif self.path == "/demo-api/files":
                self.post_file()
            else:
                self.send_error(HTTPStatus.NOT_FOUND)
        except (ValueError, UnicodeError, RecursionError) as error:
            self.json_response({"error": str(error)}, HTTPStatus.BAD_REQUEST)
        except sqlite3.Error:
            self.json_response({"error": "Хранилище временно недоступно."}, HTTPStatus.SERVICE_UNAVAILABLE)

    def log_request(self, code="-", size="-"):
        if self.path.startswith("/demo-api/events") and code in (200, "200"):
            return
        super().log_request(code, size)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8765)
    parser.add_argument("--store", type=Path, default=DEFAULT_STORE)
    parser.add_argument("--open", action="store_true", help="Open the teacher dashboard in your browser.")
    args = parser.parse_args()
    prepare_store(args.store)
    with ThreadingHTTPServer(("127.0.0.1", args.port), Handler) as server:
        server.store = args.store
        url = f"http://127.0.0.1:{server.server_port}"
        print(f"Кабинет ученика  {url}/student.html\nКабинет преподавателя  {url}/teacher.html\nКабинет родителя  {url}/parent.html?family=orlov", flush=True)
        if args.open:
            timer = Timer(0.25, webbrowser.open, args=(url + "/teacher.html",))
            timer.daemon = True
            timer.start()
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
