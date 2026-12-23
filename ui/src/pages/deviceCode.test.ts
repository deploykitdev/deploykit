import assert from "node:assert/strict";
import { test } from "node:test";
import { asTerminalShows } from "./deviceCode.ts";

test("a code typed loosely is shown as the terminal shows it", () => {
  for (const typed of ["WDJB-MJHT", "wdjbmjht", " wdjb mjht "]) {
    assert.equal(asTerminalShows(typed), "WDJB-MJHT");
  }
});
