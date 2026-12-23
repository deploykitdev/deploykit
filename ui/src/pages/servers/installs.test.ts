import assert from "node:assert/strict";
import { test } from "node:test";
import type { AgentInstall } from "../../api.ts";
import { forgetInstall, rememberedInstall, rememberInstall } from "./installs.ts";

const install: AgentInstall = {
  join: "dkj_secret",
  args: [],
  cloudInit: "",
  offlineOneLiner: "",
};

const outlivesAReload = ["localStorage", "sessionStorage", "history", "document", "indexedDB"];

test("an install's join token stays in memory, where a reload loses it", (t) => {
  for (const name of outlivesAReload) {
    const before = Object.getOwnPropertyDescriptor(globalThis, name);
    Object.defineProperty(globalThis, name, {
      configurable: true,
      get() {
        throw new Error(`a join token was taken to ${name}`);
      },
    });
    t.after(() => {
      if (before) Object.defineProperty(globalThis, name, before);
      else delete (globalThis as Record<string, unknown>)[name];
    });
  }

  rememberInstall("srv_01mabt5jjjev4rjy9xrjq2nbqg", install);
  assert.equal(rememberedInstall("srv_01mabt5jjjev4rjy9xrjq2nbqg"), install);
  forgetInstall("srv_01mabt5jjjev4rjy9xrjq2nbqg");
  assert.equal(rememberedInstall("srv_01mabt5jjjev4rjy9xrjq2nbqg"), undefined);
});
