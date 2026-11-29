import test from "node:test";
import assert from "node:assert/strict";
import { lessonCatalog, findLesson } from "../features/lesson-library/catalog.ts";

test("the workshop no longer lists or resolves the bundled lessons", () => {
  assert.deepEqual(lessonCatalog, []);
  assert.equal(findLesson("parity"), undefined);
  assert.equal(findLesson("many-and-few"), undefined);
});
