import assert from "node:assert/strict";
import { test } from "node:test";
import type { AppLogLine } from "../../api.ts";
import { addLines, maxKeptLines, plainText, readFrom } from "./logs.ts";

const line = (n: number): AppLogLine => ({ time: `2026-12-27T08:00:00.${String(n).padStart(9, "0")}Z`, container: "web", text: `line ${n}` });

test("a line read twice is kept once", () => {
  assert.deepEqual(addLines([line(1), line(2)], [line(2), line(3)]), [line(1), line(2), line(3)]);
});

test("two services printing the same at once are two lines", () => {
  const other = { ...line(1), container: "db" };
  assert.deepEqual(addLines([line(1)], [other]), [line(1), other]);
});

test("a service read before another still gets the line it printed in between", () => {
  const at = (container: string, time: string): AppLogLine => ({ time: `2026-12-27T08:00:${time}Z`, container, text: "up" });
  const kept = [at("web", "10"), at("db", "12.5")];
  const late = at("web", "12.1");
  const from = readFrom(kept);
  assert.ok(from && Date.parse(from) < Date.parse(late.time));
  assert.deepEqual(addLines(kept, [at("db", "12.5"), late]), [kept[0], late, kept[1]]);
  assert.equal(readFrom([]), undefined);
});

test("a read without news leaves the lines as they are", () => {
  const kept = [line(1), line(2)];
  assert.equal(addLines(kept, [line(2)]), kept);
});

test("the oldest lines go first once there are too many", () => {
  const kept = addLines(Array.from({ length: maxKeptLines }, (_, i) => line(i)), [line(maxKeptLines)]);
  assert.equal(kept.length, maxKeptLines);
  assert.deepEqual(kept.at(0), line(1));
  assert.deepEqual(kept.at(-1), line(maxKeptLines));
});

test("terminal escapes and control characters are left out of what is shown", () => {
  assert.equal(plainText("\u001b[36m08:08:55\u001b[0m [\u001b[1;32mSERVER\u001b[0m] up"), "08:08:55 [SERVER] up");
  assert.equal(plainText("\u001b]0;title\u0007ok"), "ok");
  assert.equal(plainText("\u001b]8;;https://example.com\u001b\\link\u001b]8;;\u001b\\"), "link");
  assert.equal(plainText("\u001b(Ba\tb\nc\r\u0000"), "a\tb\nc");
});
