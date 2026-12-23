// The message formatter, a port of text.go: the same subset of ICU
// MessageFormat, refused and formatted the same way. testdata/text.json
// holds the vectors both must pass, so the two can't drift apart.

/**
 * Params are the values a message names: whole numbers, and strings that go
 * in as they are.
 */
export type Params = Readonly<Record<string, number | string>>;

/**
 * PluralRule returns the CLDR plural category of a whole number in one
 * language: zero, one, two, few, many or other.
 */
export type PluralRule = (n: number) => string;

const pluralRules = new Map<string, PluralRule>();

export function pluralRule(tag: string): PluralRule {
  let rule = pluralRules.get(tag);
  if (!rule) {
    const rules = new Intl.PluralRules(tag);
    rule = (n) => rules.select(n);
    pluralRules.set(tag, rule);
  }
  return rule;
}

export class TextError extends Error {
  readonly reason: string;

  constructor(reason: string, pattern?: string) {
    super(pattern === undefined ? reason : `message ${quote(pattern)}: ${reason}`);
    this.reason = reason;
  }
}

type Part =
  | { kind: "text"; text: string }
  | { kind: "pound" }
  | { kind: "name"; name: string }
  | { kind: "plural"; name: string; cases: PluralCase[] };

type PluralCase = { key: string; parts: Part[] };

export class TextPattern {
  /** The word before "|" that tells apart two messages with the same English, or "". */
  readonly context: string;
  private readonly parts: Part[];

  constructor(context: string, parts: Part[]) {
    this.context = context;
    this.parts = parts;
  }

  /**
   * placeholders returns the name of each value the pattern takes, and
   * whether it is a plural's, which must be a whole number.
   */
  placeholders(): Map<string, boolean> {
    const names = new Map<string, boolean>();
    const walk = (parts: Part[]) => {
      for (const part of parts) {
        if (part.kind === "name") {
          names.set(part.name, names.get(part.name) ?? false);
        } else if (part.kind === "plural") {
          names.set(part.name, true);
          for (const c of part.cases) walk(c.parts);
        }
      }
    };
    walk(this.parts);
    return names;
  }

  plurals(): { name: string; keys: string[] }[] {
    return this.parts.flatMap((part) => (part.kind === "plural" ? [{ name: part.name, keys: part.cases.map((c) => c.key) }] : []));
  }

  /**
   * A value is never read as a pattern, so braces in a name stay braces. A
   * placeholder with no value it can use stays as written,
   * {name}, where a test or a reader will see it.
   */
  format(params: Params, plural: PluralRule): string {
    return formatParts(this.parts, params, plural, "");
  }
}

function formatParts(parts: Part[], params: Params, plural: PluralRule, pound: string): string {
  let out = "";
  for (const part of parts) {
    switch (part.kind) {
      case "text":
        out += part.text;
        break;
      case "pound":
        out += pound;
        break;
      case "name": {
        const value = Object.hasOwn(params, part.name) ? params[part.name] : undefined;
        if (typeof value === "string") out += value;
        else if (isWholeNumber(value)) out += String(value);
        else out += `{${part.name}}`;
        break;
      }
      case "plural": {
        const n = Object.hasOwn(params, part.name) ? params[part.name] : undefined;
        if (!isWholeNumber(n)) {
          out += `{${part.name}}`;
          break;
        }
        const digits = String(n);
        const c = find(part.cases, `=${digits}`) ?? find(part.cases, plural(n)) ?? find(part.cases, "other");
        out += formatParts(c!.parts, params, plural, digits);
        break;
      }
    }
  }
  return out;
}

// Only an integer counts: Go's Params hold whole numbers as int or int64.
function isWholeNumber(v: unknown): v is number {
  return typeof v === "number" && Number.isInteger(v);
}

function find(cases: PluralCase[], key: string): PluralCase | undefined {
  return cases.find((c) => c.key === key);
}

/**
 * parseText parses a message pattern, and throws a TextError for anything
 * outside the grammar:
 *
 *	message = [ context "|" ] *( text / "{" name "}" / plural )
 *	plural  = "{" name "," "plural" "," 1*( key "{" *( text / "{" name "}" / "#" ) "}" ) "}"
 *	key     = "zero" / "one" / "two" / "few" / "many" / "other" / "=" 1*DIGIT
 *	context = name, in lower case
 *
 * A plural needs an other case and can't hold another plural. Everything
 * else MessageFormat has is refused, and not ignored: select, number and
 * date formats, offsets, quoting with apostrophes, and tags.
 */
export function parseText(s: string): TextPattern {
  let context = "";
  let body = s;
  const i = s.indexOf("|");
  if (i > 0 && isTextName(s.slice(0, i)) && s.slice(0, i).toLowerCase() === s.slice(0, i)) {
    context = s.slice(0, i);
    body = s.slice(i + 1);
  }
  try {
    return new TextPattern(context, parseParts(body, false)[0]);
  } catch (err) {
    throw new TextError((err as Error).message, s);
  }
}

// parseParts reads parts to the end of s or, in a plural case, to the case's
// closing brace, and returns what follows it.
function parseParts(s: string, inCase: boolean): [Part[], string] {
  const parts: Part[] = [];
  while (s !== "") {
    let i = s.search(/[{}#'<|]/);
    if (i < 0) i = s.length;
    if (i > 0) {
      parts.push({ kind: "text", text: s.slice(0, i) });
      s = s.slice(i);
      continue;
    }
    switch (s[0]) {
      case "}":
        if (!inCase) throw new TextError("} without {");
        return [parts, s.slice(1)];
      case "#":
        parts.push(inCase ? { kind: "pound" } : { kind: "text", text: "#" });
        s = s.slice(1);
        break;
      case "'":
        // MessageFormat quotes with an apostrophe before one of these.
        // Refusing that leaves no quoting rules to own, and "can't" needs
        // none.
        if (s.length > 1 && "'{}#|".includes(s[1])) throw new TextError(`quoting isn't supported: ${quote(s.slice(0, 2))}`);
        parts.push({ kind: "text", text: "'" });
        s = s.slice(1);
        break;
      case "<":
      case "|":
        throw new TextError(`${quote(s[0])} isn't supported in a message`);
      case "{": {
        const [part, rest] = parsePlaceholder(s, inCase);
        parts.push(part);
        s = rest;
        break;
      }
    }
  }
  if (inCase) throw new TextError("{ without }");
  return [parts, ""];
}

// parsePlaceholder reads the {name} or {name, plural, …} that s starts with,
// and returns what follows it.
function parsePlaceholder(s: string, inCase: boolean): [Part, string] {
  const end = s.search(/[,}]/);
  if (end < 0) throw new TextError("{ without }");
  const name = trimSpace(s.slice(1, end));
  if (!isTextName(name)) throw new TextError(`placeholder name ${quote(name)}`);
  if (s[end] === "}") return [{ kind: "name", name }, s.slice(end + 1)];
  if (inCase) throw new TextError(`{${name}, …} inside a plural`);

  let rest = trimSpace(s.slice(end + 1));
  const isPlural = rest.startsWith("plural");
  if (isPlural) rest = rest.slice("plural".length);
  rest = trimSpace(rest);
  const hasCases = rest.startsWith(",");
  if (hasCases) rest = rest.slice(1);
  if (!isPlural || !hasCases) throw new TextError(`{${name}, …}: only plural is supported`);

  const cases: PluralCase[] = [];
  for (;;) {
    rest = trimSpace(rest);
    if (rest === "") throw new TextError(`{${name}, plural, …} without }`);
    if (rest[0] === "}") {
      rest = rest.slice(1);
      break;
    }
    const open = rest.indexOf("{");
    if (open < 0) throw new TextError(`{${name}, plural, …}: a case needs {`);
    const key = trimSpace(rest.slice(0, open));
    if (!isPluralKey(key)) throw new TextError(`{${name}, plural, …}: unknown case ${quote(key)}`);
    if (find(cases, key)) throw new TextError(`{${name}, plural, …}: case ${quote(key)} twice`);
    let body: Part[];
    try {
      [body, rest] = parseParts(rest.slice(open + 1), true);
    } catch (err) {
      throw new TextError(`{${name}, plural, …}: case ${quote(key)}: ${(err as Error).message}`);
    }
    cases.push({ key, parts: body });
  }
  if (!find(cases, "other")) throw new TextError(`{${name}, plural, …} needs an other case`);
  return [{ kind: "plural", name, cases }, rest];
}

const maxExact = 2n ** 63n - 1n;

function isPluralKey(key: string): boolean {
  switch (key) {
    case "zero":
    case "one":
    case "two":
    case "few":
    case "many":
    case "other":
      return true;
  }
  // As Go's strconv.ParseUint(digits, 10, 63), without a leading zero: =01
  // would never match, since the case for 1 is looked up as =1.
  return /^=(0|[1-9][0-9]*)$/.test(key) && BigInt(key.slice(1)) <= maxExact;
}

function isTextName(s: string): boolean {
  return /^[A-Za-z_][A-Za-z0-9_]*$/.test(s);
}

// trimSpace trims what Go's strings.TrimSpace does, which differs from
// String.prototype.trim: it trims U+0085 and keeps U+FEFF.
function trimSpace(s: string): string {
  return s.replace(/^[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+|[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+$/g, "");
}

function quote(s: string): string {
  return JSON.stringify(s);
}
