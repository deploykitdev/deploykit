import assert from "node:assert/strict";
import { test } from "node:test";
import { checkCatalog, checkMessages, extractMessages, isMessageSource, type Message } from "./check.ts";

test("picks the files that hold messages", () => {
  assert.ok(isMessageSource("src/pages/LogIn.tsx"));
  assert.ok(isMessageSource("src/api.ts"));
  assert.ok(!isMessageSource("src/lang/check.test.ts"));
  assert.ok(!isMessageSource("src/limits.gen.ts"));
  assert.ok(!isMessageSource("src/vite-env.d.ts"));
  assert.ok(!isMessageSource("src/lang/pt.json"));
});

test("finds every t() message, and only those", () => {
  const page = [
    `import { t } from "../lang";`,
    `// t("In a line comment.")`,
    `/* t("In a block comment.") */`,
    `export function Page() {`,
    `  const re = /t\\("In a regex."\\)/;`,
    `  return (`,
    `    <p title={t('Single "quoted".')}>`,
    `      Don't break on JSX text, it's "plain" {t("Double \\"escaped\\".")}`,
    `      {t(\`Back\\\`tick.\`)}`,
    `      {t(`,
    `        "Broken {n, plural, one {# line} other {# lines}}.",`,
    `        { n: 2 },`,
    `      )}`,
    `      {"t('In a string.')"} {format("x")} {obj.t("A method.")}`,
    `    </p>`,
    `  );`,
    `}`,
  ].join("\n");
  const { messages, problems } = extractMessages([
    { path: "src/Page.tsx", text: page },
    { path: "src/other.ts", text: `export const ö = "ö😀";\nexport const x = t("Another file.");` },
  ]);
  assert.deepEqual(problems, []);
  assert.deepEqual(messages, [
    { text: `Single "quoted".`, at: "src/Page.tsx:7" },
    { text: `Double "escaped".`, at: "src/Page.tsx:8" },
    { text: "Back`tick.", at: "src/Page.tsx:9" },
    { text: "Broken {n, plural, one {# line} other {# lines}}.", at: "src/Page.tsx:10" },
    { text: "Another file.", at: "src/other.ts:2" },
  ]);
});

test("reports a t() call whose message isn't a literal", () => {
  const { messages, problems } = extractMessages([{ path: "src/a.ts", text: "t(message);\nt(`Hi ${name}`);\nt();" }]);
  assert.deepEqual(messages, []);
  assert.deepEqual(problems, [
    "src/a.ts:1: t() takes a string literal, so its message can be found",
    "src/a.ts:2: t() takes a string literal, so its message can be found",
    "src/a.ts:3: t() takes a string literal, so its message can be found",
  ]);
});

test("reports t under another name, where its messages can't be found", () => {
  const lang = `import { t } from "./lang";`;
  const { problems } = extractMessages([
    { path: "src/a.ts", text: `import { t as tr } from "./lang";\ntr("Lost.");` },
    { path: "src/b.ts", text: `${lang}\nconst say = t;\nsay("Lost.");\nt("Found.");` },
    { path: "src/c.ts", text: `${lang}\nlabels.map(t);\nexport const x = { t, u: t };` },
    { path: "src/named.ts", text: `${lang}\nexport const x = { t: 1 };\nx.t;` },
    { path: "src/other.ts", text: `ticks.map((t) => t * 2);` },
  ]);
  const problem = `t is only ever called, by that name, so its messages can be found`;
  assert.deepEqual(problems, [`src/a.ts:1: ${problem}`, `src/b.ts:2: ${problem}`, `src/c.ts:2: ${problem}`, `src/c.ts:3: ${problem}`, `src/c.ts:3: ${problem}`]);
});

test("reports a message that doesn't parse", () => {
  const problems = checkMessages([
    { text: "Fine {name}.", at: "src/a.ts:1" },
    { text: "Don't use '{' here.", at: "src/a.ts:2" },
  ]);
  assert.deepEqual(problems, [`src/a.ts:2: "Don't use '{' here." doesn't parse: quoting isn't supported: "'{"`]);
});

const files = "{n, plural, one {# file} other {# files}}";
const messages: Message[] = [
  { text: "Log in", at: "src/a.ts:1" },
  { text: "Hello {name}.", at: "src/a.ts:2" },
  { text: files, at: "src/a.ts:3" },
  { text: "server|Enter a name.", at: "src/a.ts:4" },
  { text: "Log in", at: "src/b.ts:9" },
];
const complete = {
  "Log in": "Zaloguj się",
  "Hello {name}.": "Cześć {name}.",
  [files]: "{n, plural, one {# plik} few {# pliki} many {# plików} other {# pliku}}",
  "server|Enter a name.": "Nazwij serwer.",
};

test("passes a complete catalog", () => {
  assert.deepEqual(checkCatalog("pl.json", "pl", complete, messages), []);
});

test("reports a message with no translation", () => {
  const { "Log in": _, ...catalog } = complete;
  assert.deepEqual(checkCatalog("pl.json", "pl", catalog, messages), [`pl.json: no translation of "Log in"`]);
});

test("reports a key no message uses", () => {
  const catalog = { ...complete, "Log out": "Wyloguj się", "Enter a name.": "Podaj nazwę." };
  assert.deepEqual(checkCatalog("pl.json", "pl", catalog, messages), [
    `pl.json: "Log out" is no t() call's message`,
    `pl.json: "Enter a name." is no t() call's message`,
  ]);
});

test("reports a translation that doesn't parse or isn't a string", () => {
  const catalog = { ...complete, "Hello {name}.": "Cześć {name.", "Log in": 3 };
  assert.deepEqual(checkCatalog("pl.json", "pl", catalog, messages), [
    `pl.json: the translation of "Log in" isn't a string`,
    `pl.json: the translation of "Hello {name}." doesn't parse: { without }`,
  ]);
});

test("reports a translation whose placeholders differ", () => {
  const catalog = { ...complete, "Hello {name}.": "Cześć {imie}.", "Log in": "Zaloguj {name}", [files]: "{n} pliki" };
  assert.deepEqual(checkCatalog("pl.json", "pl", catalog, messages), [
    `pl.json: the translation of "Log in" takes {name}, where the English takes none`,
    `pl.json: the translation of "Hello {name}." takes {imie}, where the English takes {name}`,
    `pl.json: the translation of "${files}" takes {n}, where the English takes {n, plural}`,
  ]);
});

test("reports a plural that lacks a case the locale needs", () => {
  const catalog = { ...complete, [files]: "{n, plural, =0 {brak} one {# plik} other {# pliku}}" };
  assert.deepEqual(checkCatalog("pl.json", "pl", catalog, messages), [
    `pl.json: the translation of "${files}" needs the few, many case of {n, plural} for pl`,
  ]);
  // English has only one and other, and =N cases are always allowed.
  const english = { [files]: "{n, plural, =0 {No files} one {# file} other {# files}}" };
  assert.deepEqual(checkCatalog("en-GB.json", "en-GB", english, [{ text: files, at: "src/a.ts:3" }]), []);
});

test("reports a tag that isn't a locale", () => {
  assert.deepEqual(checkCatalog("pt_BR.json", "pt_BR", {}, messages), [`pt_BR.json: "pt_BR" isn't a locale tag`]);
  assert.deepEqual(checkCatalog("xx.json", "xx", {}, messages), [`xx.json: "xx" is a locale with no plural rules`]);
});
