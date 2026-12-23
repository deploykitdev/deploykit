import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { checkCatalog, checkMessages, extractMessages, isMessageSource, type Source } from "../src/lang/check.ts";

const ui = join(import.meta.dirname, "..");

const sources: Source[] = readdirSync(join(ui, "src"), { recursive: true, encoding: "utf8" })
  .map((name) => `src/${name.split("\\").join("/")}`)
  .filter(isMessageSource)
  .sort()
  .map((path) => ({ path, text: readFileSync(join(ui, path), "utf8") }));

const { messages, problems } = extractMessages(sources);
problems.push(...checkMessages(messages));

const catalogs = readdirSync(join(ui, "src/lang"))
  .filter((name) => name.endsWith(".json"))
  .sort();
for (const name of catalogs) {
  const path = `src/lang/${name}`;
  let catalog: unknown;
  try {
    catalog = JSON.parse(readFileSync(join(ui, path), "utf8"));
  } catch (err) {
    problems.push(`${path}: ${(err as Error).message}`);
    continue;
  }
  if (typeof catalog !== "object" || catalog === null || Array.isArray(catalog)) {
    problems.push(`${path}: a catalog is one object, English message to translation`);
    continue;
  }
  problems.push(...checkCatalog(path, name.slice(0, -".json".length), catalog as Record<string, unknown>, messages));
}

if (problems.length > 0) {
  console.error(problems.join("\n"));
  process.exit(1);
}
const count = new Set(messages.map((m) => m.text)).size;
console.log(`Checked ${count} ${count === 1 ? "message" : "messages"} across ${catalogs.length} ${catalogs.length === 1 ? "catalog" : "catalogs"}.`);
