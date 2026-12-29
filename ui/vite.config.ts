import { writeFileSync } from "node:fs";
import { relative } from "node:path";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// keepDist puts back the .gitkeep that a build's emptyOutDir removes. Git
// tracks dist/ through it, and the Go package that embeds dist/ fails to
// compile without the directory.
function keepDist(): Plugin {
  return {
    name: "deploykit-keep-dist",
    apply: "build",
    closeBundle() {
      writeFileSync("dist/.gitkeep", "");
    },
  };
}

const pagesInFirstFile = ["LogIn", "Register", "NotFound", "Placeholder", "PageError"].map((name) => `src/pages/${name}.tsx`);

function keepPagesOutOfFirstFile(): Plugin {
  return {
    name: "deploykit-first-file",
    apply: "build",
    buildEnd(failed) {
      if (failed) return;
      const pathOf = (id: string) => relative(import.meta.dirname, id);
      const entries = [...this.getModuleIds()].filter((id) => this.getModuleInfo(id)?.isEntry);
      const chains = new Map(entries.map((id) => [id, pathOf(id)]));
      const misplaced: string[] = [];
      for (const [id, chain] of chains) {
        if (/^src\/(pages|mocks|design)\/.*\.tsx$/.test(pathOf(id)) && !pagesInFirstFile.includes(pathOf(id))) {
          misplaced.push(chain);
          continue;
        }
        for (const next of this.getModuleInfo(id)?.importedIds ?? []) {
          if (!chains.has(next)) chains.set(next, `${chain} > ${pathOf(next)}`);
        }
      }
      if (misplaced.length > 0) this.error(`every visit would load these pages, so load them with page(() => import("…")):\n${misplaced.join("\n")}`);
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist(), keepPagesOutOfFirstFile()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
});
