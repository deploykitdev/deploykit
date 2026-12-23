import { writeFileSync } from "node:fs";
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

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDist()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
});
