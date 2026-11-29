import { randomUUID } from "node:crypto";

export async function prepareStudy(send, tutor) {
  const classification = {track: "school", grade_min: 5, grade_max: 11, difficulty: 1};
  const course = await send("seed_course", "/api/v1/catalog/courses", tutor,
    {...classification, title: "Synthetic course", visibility: "linked_students"}, 201);
  const coursePath = `/api/v1/catalog/courses/${course.id}`;
  const topic = await send("seed_topic", `${coursePath}/topics`, tutor, {title: "Synthetic numbers"}, 201);
  await send("publish_course", `${coursePath}/publish`, tutor, {}, 200);
  await send("publish_topic", `/api/v1/catalog/topics/${topic.id}/publish`, tutor, {}, 200);
  const lesson = await send("seed_lesson", `${coursePath}/lessons`, tutor,
    {...classification, title: "Synthetic arithmetic", topic_id: topic.id}, 201);
  const lessonPath = `/api/v1/catalog/lessons/${lesson.id}`;
  const exercise = await send("seed_exercise", `${lessonPath}/exercises`, tutor, {
    kind: "numeric", prompt: "3 + 4", difficulty: 1, expected_revision: lesson.draft_revision,
    answer_key: {answer: "7"}, request_nonce: randomUUID(),
  }, 201);
  await send("publish_lesson", `${lessonPath}/publish`, tutor, {expected_revision: exercise.draft_revision}, 200);
  const bank = await send("seed_bank", "/api/v1/exercise-bank", tutor,
    {lesson_id: lesson.id, exercise_id: exercise.id, grade: 9, direction: "oge", topic: "Synthetic numbers",
      exam_number: 7, source: "Synthetic fixture", attribution: "Synthetic tutor", rights_status: "own", license: "Synthetic"}, 201);
  const collection = await send("seed_collection", "/api/v1/bank-collections", tutor,
    {request_id: randomUUID(), title: "Synthetic test collection", course_id: course.id, topic_id: topic.id, bank_ids: [bank.id]}, 201);
  const spec = await send("seed_exam", "/api/v1/exam-specifications", tutor,
    {request_id: randomUUID(), collection_id: collection.id, title: "Synthetic mock exam", direction: "oge",
      year: 2026, duration_seconds: 120, slots: [{number: 7, count: 1, points: 1}]}, 201);
  await send("publish_exam", `/api/v1/exam-specifications/${spec.id}/publish`, tutor, {}, 200);
  return spec.id;
}

export async function completeStudy(send, student, specificationId) {
  const session = await send("exam_start", "/api/v1/study-sessions", student,
    {request_id: randomUUID(), specification_id: specificationId, mode: "exam"}, 201);
  const {attempt, version} = session.state;
  const lesson = `/api/v1/catalog/lessons/${attempt.lesson_id}`;
  const runPath = `${lesson}/learning-attempts/${attempt.id}`;
  const exercise = version.exercises[0];
  await send("exam_navigate", `${runPath}/navigate`, student, {request_id: randomUUID(), step: `exercise:${exercise.id}`}, 200);
  await send("exercise_submit", `${lesson}/exercises/${exercise.id}/attempts`, student, {
    request_id: randomUUID(), version_id: version.id, learning_attempt_id: attempt.id, answer: {value: "7"},
  }, 201);
  await send("exam_complete", `${runPath}/complete`, student, {request_id: randomUUID()}, 200);
}

export function syntheticPDF() {
  const contents = "BT /F1 16 Tf 50 150 Td (Synthetic load fixture) Tj ET\n";
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    `<< /Length ${contents.length} >>\nstream\n${contents}endstream`,
  ];
  let document = "%PDF-1.4\n";
  const offsets = objects.map((object, i) => {
    const offset = document.length;
    document += `${i + 1} 0 obj\n${object}\nendobj\n`;
    return `${String(offset).padStart(10, "0")} 00000 n \n`;
  });
  const xref = document.length;
  document += `xref\n0 6\n0000000000 65535 f \n${offsets.join("")}trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  return Buffer.from(document, "ascii").toString("base64");
}
