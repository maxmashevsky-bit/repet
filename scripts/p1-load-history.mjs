import { readFileSync } from "node:fs";
import { randomUUID } from "node:crypto";

export async function measureHistory({ sql, request, send, fixture, specification, summarize }) {
  const tutor = { token: fixture.tutorToken };
  const study = await send("history_seed", "/api/v1/study-sessions", fixture,
    { request_id: randomUUID(), specification_id: specification, mode: "exam" }, 201);
  const studyId = study.state.attempt.id;
  const lessonId = study.state.attempt.lesson_id;
  await send("history_seed_complete", `/api/v1/catalog/lessons/${lessonId}/learning-attempts/${studyId}/complete`,
    fixture, { request_id: randomUUID() }, 200);
  sql(readFileSync(new URL("./p1-history-fixture.sql", import.meta.url), "utf8"));

  const pages = [];
  for (const [section, path, actor] of [
    ["catalog", "/api/v1/catalog/courses", tutor],
    ["bank", "/api/v1/exercise-bank", tutor],
    ["history", "/api/v1/study-sessions", fixture],
  ]) {
    for (const offset of [0, 300, 570]) {
      const samples = [];
      let ids;
      for (let n = 0; n < 8; n++) {
        const { response, body, ms } = await request(`${path}?offset=${offset}&limit=20`, actor);
        const page = JSON.parse(body);
        if (!response.ok || page.items.length !== 20 || page.total < 600) {
          throw new Error(`Incomplete ${section} fixture at offset ${offset}`);
        }
        const current = page.items.map(item => item.id).join(",");
        if (ids !== undefined && ids !== current) throw new Error(`Unstable order for ${section} at offset ${offset}`);
        ids = current;
        samples.push({ ms, failed: false });
      }
      pages.push({ section, offset, ...summarize(samples) });
    }
  }

  const conversation = `/api/v1/messages/conversations/${fixture.conversation}`;
  const chat = [];
  const referenceLesson = sql("select lesson_id from lesson_versions where title='Synthetic bank fixture'");
  const countQueries = () => Number(sql(`select coalesce(sum(calls),0) from pg_stat_statements
    where (query like '%messages_page as materialized%'
       or (query like '%select exists(%' and query like '%from conversations c%' and query like '%r.status%'))
       and query not like '%pg_stat_statements%';`));
  for (const references of [0, 1, 25]) {
    const currentCount = chat.at(-1)?.references ?? 0;
    for (let n = currentCount; n < references; n++) {
      const result = await request(conversation, tutor, {
        method: "POST",
        headers: { "Idempotency-Key": randomUUID() },
        body: JSON.stringify({ lesson_id: referenceLesson }),
      });
      if (result.response.status !== 201) throw new Error("Chat reference fixture failed");
    }
    const before = countQueries();
    const result = await request(conversation, fixture);
    const calls = countQueries() - before;
    const visible = JSON.parse(result.body).messages.filter(item => item.attachment?.available).length;
    if (!result.response.ok || visible !== references) throw new Error("Unexpected chat reference projection");
    if (calls < 1 || (chat.length && calls !== chat[0].calls)) throw new Error("Chat SQL round trips grew with references");
    chat.push({ references, calls, ms: Number(result.ms.toFixed(2)) });
  }
  return { pages, chat };
}
