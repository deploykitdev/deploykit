import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { parseText, pluralRule, TextError, type Params } from "./text.ts";

// The vectors text.go runs too.
const vectors = JSON.parse(readFileSync(new URL("../../../testdata/text.json", import.meta.url), "utf8")) as {
  format: { text: string; params: Params; want: string }[];
  refused: string[];
};

test("formats every vector as text.go does", () => {
  assert.ok(vectors.format.length > 0);
  for (const v of vectors.format) {
    assert.equal(parseText(v.text).format(v.params, pluralRule("en")), v.want, `${v.text} with ${JSON.stringify(v.params)}`);
  }
});

test("refuses every vector text.go refuses", () => {
  assert.ok(vectors.refused.length > 0);
  for (const text of vectors.refused) {
    assert.throws(() => parseText(text), TextError, text);
  }
});

test("counts only integers as whole numbers", () => {
  const p = parseText("{n} {n, plural, one {# day} other {# days}}");
  assert.equal(p.format({ n: 1.5 }, pluralRule("en")), "{n} {n}");
  assert.equal(p.format({ n: 1 }, pluralRule("en")), "1 1 day");
});

test("reads the context", () => {
  assert.equal(parseText("server|Enter a name.").context, "server");
  assert.equal(parseText("Enter a name.").context, "");
});

test("lists placeholders and plurals", () => {
  const p = parseText("{who}: {n, plural, =0 {none} one {# for {who}} other {# for {name}}}");
  assert.deepEqual([...p.placeholders()].sort(), [["n", true], ["name", false], ["who", false]]);
  assert.deepEqual(p.plurals(), [{ name: "n", keys: ["=0", "one", "other"] }]);
});

test("allows exact cases up to Go's 63 bits", () => {
  parseText("{n, plural, =9223372036854775807 {a} other {b}}");
  assert.throws(() => parseText("{n, plural, =9223372036854775808 {a} other {b}}"), TextError);
});
