import { parseText, pluralRule, type Params, type TextPattern } from "./text.ts";

export type { Params } from "./text.ts";

export type Catalog = Readonly<Record<string, string>>;

let current = { tag: "en", catalog: {} as Catalog };

export function setLocale(tag: string, catalog: Catalog) {
  current = { tag, catalog };
}

export function locale(): string {
  return current.tag;
}

/**
 * It is only the editor's early warning: a constant passed by name gets past
 * it, and `pnpm check:messages` is what refuses that, in the build.
 */
type Literal<S extends string> = string extends S ? never : {} extends Record<S, 0> ? never : IsUnion<S> extends true ? never : S;

type IsUnion<T, U = T> = T extends unknown ? ([U] extends [T] ? false : true) : never;

/**
 * t returns text in the current locale, with params filled in: the catalog's
 * translation of text if it has one that parses, else the English.
 */
export function t<const S extends string>(text: Literal<S>, params: Params = {}): string {
  const translation = Object.hasOwn(current.catalog, text) ? parse(current.catalog[text]) : null;
  if (translation) {
    return translation.format(params, pluralRule(current.tag));
  }
  // English, or a pattern that doesn't parse as written, as text.go does.
  return parse(text)?.format(params, pluralRule("en")) ?? text;
}

const parsed = new Map<string, TextPattern | null>();

function parse(text: string): TextPattern | null {
  let p = parsed.get(text);
  if (p === undefined) {
    try {
      p = parseText(text);
    } catch {
      p = null;
    }
    parsed.set(text, p);
  }
  return p;
}
