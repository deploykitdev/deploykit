import { isCallExpression, isIdentifier, isImportSpecifier, isNoSubstitutionTemplateLiteral, isShorthandPropertyAssignment, isStringLiteral } from "typescript/unstable/ast/is";
import { getTokenPosOfNode, type Node, type SourceFile } from "typescript/unstable/ast";
import { createVirtualFileSystem } from "typescript/unstable/fs";
import { API } from "typescript/unstable/sync";
import { parseText, TextError, type TextPattern } from "./text.ts";

/** Source is a file of the dashboard, by its path from ui/. */
export type Source = { path: string; text: string };

export type Message = { text: string; at: string };

export function isMessageSource(path: string): boolean {
  return /\.tsx?$/.test(path) && !/\.(test|gen|d)\.tsx?$/.test(path);
}

export function extractMessages(sources: Source[]): { messages: Message[]; problems: string[] } {
  const root = "/__messages__/";
  const files: Record<string, string> = {};
  for (const s of sources) files[root + s.path] = s.text;
  files[root + "tsconfig.json"] = JSON.stringify({
    files: sources.map((s) => root + s.path),
    compilerOptions: { noLib: true, noResolve: true, types: [], jsx: "preserve", allowJs: true },
  });
  const vfs = createVirtualFileSystem(files);
  const api = new API({ cwd: root, fs: { ...vfs, readFile: (name) => vfs.readFile!(name) ?? null } });

  const messages: Message[] = [];
  const problems: string[] = [];
  try {
    const project = api.updateSnapshot({ openProjects: [root + "tsconfig.json"] }).getProjects()[0];
    for (const s of sources) {
      const file = project.program.getSourceFile(root + s.path);
      if (!file) {
        problems.push(`${s.path}: TypeScript didn't read it`);
        continue;
      }
      let importsT = false;
      const visit = (node: Node) => {
        if (isImportSpecifier(node) && node.name.text === "t") importsT = true;
        if (isRenamedT(node) || (importsT && isUncalledT(node))) {
          problems.push(`${s.path}:${line(file, node)}: t is only ever called, by that name, so its messages can be found`);
        }
        if (isCallExpression(node) && isIdentifier(node.expression) && node.expression.text === "t") {
          const at = `${s.path}:${line(file, node)}`;
          const arg = node.arguments[0];
          if (arg && (isStringLiteral(arg) || isNoSubstitutionTemplateLiteral(arg))) {
            messages.push({ text: arg.text, at });
          } else {
            problems.push(`${at}: t() takes a string literal, so its message can be found`);
          }
        }
        node.forEachChild((child) => {
          visit(child);
        });
      };
      visit(file);
    }
  } finally {
    api.close();
  }
  return { messages, problems };
}

function isRenamedT(node: Node): boolean {
  return isImportSpecifier(node) && node.propertyName?.text === "t";
}

function isUncalledT(node: Node): boolean {
  if (!isIdentifier(node) || node.text !== "t") return false;
  if (isCallExpression(node.parent) && node.parent.expression === node) return false;
  const isName = "name" in node.parent && node.parent.name === node;
  return !isName || isShorthandPropertyAssignment(node.parent);
}

function line(file: SourceFile, node: Node): number {
  return file.getLineAndCharacterOfPosition(getTokenPosOfNode(node, file)).line + 1;
}

export function checkMessages(messages: Message[]): string[] {
  const problems: string[] = [];
  for (const m of messages) {
    const err = parseError(m.text);
    if (err) problems.push(`${m.at}: ${quote(m.text)} doesn't parse: ${err}`);
  }
  return problems;
}

export function checkCatalog(name: string, tag: string, catalog: Readonly<Record<string, unknown>>, messages: Message[]): string[] {
  let categories: string[];
  try {
    if (Intl.PluralRules.supportedLocalesOf(tag).length === 0) {
      return [`${name}: ${quote(tag)} is a locale with no plural rules`];
    }
    categories = new Intl.PluralRules(tag).resolvedOptions().pluralCategories;
  } catch {
    return [`${name}: ${quote(tag)} isn't a locale tag`];
  }

  const problems: string[] = [];
  const used = new Set(messages.map((m) => m.text));
  for (const text of used) {
    if (!Object.hasOwn(catalog, text)) problems.push(`${name}: no translation of ${quote(text)}`);
  }
  for (const [text, translation] of Object.entries(catalog)) {
    if (!used.has(text)) {
      problems.push(`${name}: ${quote(text)} is no t() call's message`);
      continue;
    }
    if (typeof translation !== "string") {
      problems.push(`${name}: the translation of ${quote(text)} isn't a string`);
      continue;
    }
    let english: TextPattern;
    let translated: TextPattern;
    try {
      english = parseText(text);
    } catch {
      continue; // checkMessages reports it
    }
    try {
      translated = parseText(translation);
    } catch (err) {
      problems.push(`${name}: the translation of ${quote(text)} doesn't parse: ${reason(err)}`);
      continue;
    }
    const want = describePlaceholders(english);
    const got = describePlaceholders(translated);
    if (want !== got) {
      problems.push(`${name}: the translation of ${quote(text)} takes ${got || "no values"}, where the English takes ${want || "none"}`);
    }
    for (const plural of translated.plurals()) {
      const missing = categories.filter((c) => !plural.keys.includes(c));
      if (missing.length > 0) {
        problems.push(`${name}: the translation of ${quote(text)} needs the ${missing.join(", ")} case of {${plural.name}, plural} for ${tag}`);
      }
    }
  }
  return problems;
}

function describePlaceholders(p: TextPattern): string {
  return [...p.placeholders()]
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([name, plural]) => (plural ? `{${name}, plural}` : `{${name}}`))
    .join(", ");
}

function parseError(text: string): string | null {
  try {
    parseText(text);
    return null;
  } catch (err) {
    return reason(err);
  }
}

function reason(err: unknown): string {
  return err instanceof TextError ? err.reason : String(err);
}

function quote(s: string): string {
  return JSON.stringify(s);
}
