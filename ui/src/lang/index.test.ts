import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { locale, setLocale, t } from "./index.ts";

afterEach(() => setLocale("en", {}));

const files = "{n, plural, one {# file} other {# files}}";

test("answers in English by default", () => {
  assert.equal(locale(), "en");
  assert.equal(t("Log in"), "Log in");
  assert.equal(t("{n, plural, one {# file} other {# files}}", { n: 1 }), "1 file");
  assert.equal(t("server|Enter a name."), "Enter a name.");
});

test("answers from the catalog", () => {
  setLocale("pt", { "Log in": "Entrar", [files]: "{n, plural, one {# ficheiro} other {# ficheiros}}" });
  assert.equal(locale(), "pt");
  assert.equal(t("Log in"), "Entrar");
  assert.equal(t("{n, plural, one {# file} other {# files}}", { n: 2 }), "2 ficheiros");
});

test("falls back to English for a missing key", () => {
  setLocale("pt", { "Log in": "Entrar" });
  assert.equal(t("Create account"), "Create account");
  assert.equal(t("Use at most {max} characters.", { max: 100 }), "Use at most 100 characters.");
});

test("falls back to English for a translation that doesn't parse", () => {
  setLocale("pt", { "Hello {name}.": "Olá {name." });
  assert.equal(t("Hello {name}.", { name: "Jo" }), "Hello Jo.");
});

test("files a context as part of the key", () => {
  setLocale("pt", { "server|Enter a name.": "Dê um nome ao servidor.", "Enter a name.": "Escreva um nome." });
  assert.equal(t("server|Enter a name."), "Dê um nome ao servidor.");
  assert.equal(t("Enter a name."), "Escreva um nome.");
});

test("chooses plural cases by the locale's rules", () => {
  setLocale("pl", { [files]: "{n, plural, one {# plik} few {# pliki} many {# plików} other {# pliku}}" });
  const got = [1, 2, 5, 22, 25].map((n) => t("{n, plural, one {# file} other {# files}}", { n }));
  assert.deepEqual(got, ["1 plik", "2 pliki", "5 plików", "22 pliki", "25 plików"]);
});

test("ignores the catalog's inherited keys", () => {
  setLocale("pt", {});
  assert.equal(t("toString"), "toString");
});

// These lines are checked by `pnpm typecheck`, not at run time.
export function literalsOnly(name: string, cond: boolean) {
  const message: string = "Log in";
  const literal = "Log in";
  t("Log in");
  t(literal);
  t(`Log in`);
  // @ts-expect-error a string variable has no message to find
  t(message);
  // @ts-expect-error neither does a template literal with a value in it
  t(`Hello ${name}`);
  // @ts-expect-error nor a choice between two
  t(cond ? "Log in" : "Log out");
}
