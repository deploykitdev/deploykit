import assert from "node:assert/strict";
import { test } from "node:test";
import { behindOffsetY, drop, peek, scale } from "./dialogStack.ts";

test("the dialog behind shows only its top, peek px above the front one", () => {
  for (const frontHeight of [180, 243, 360]) {
    const frontTop = -frontHeight / 2 + drop;
    const shownTop = behindOffsetY(frontHeight) - (scale * frontHeight) / 2;
    assert.equal(Math.round((frontTop - shownTop) * 1000) / 1000, peek);
  }
});
