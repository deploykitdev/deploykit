import assert from "node:assert/strict";
import { test } from "node:test";
import { centreCrop, clampCrop, exportSide, exportType, maxZoom, moveCrop, placement, sourceRect, zoomCrop } from "./crop.ts";

const wide = { width: 1500, height: 1000 };
const tall = { width: 900, height: 1600 };

test("starts on the central square, filling the frame", () => {
  assert.deepEqual(sourceRect(wide, centreCrop(wide)), { x: 250, y: 0, width: 1000, height: 1000 });
  assert.deepEqual(sourceRect(tall, centreCrop(tall)), { x: 0, y: 350, width: 900, height: 900 });
});

test("zooms from the shortest side filling the frame to the kept size, at most 8×", () => {
  assert.equal(maxZoom(wide), 1000 / 256);
  assert.equal(maxZoom({ width: 8000, height: 6000 }), 8);
  // Too small to zoom at all.
  assert.equal(maxZoom({ width: 300, height: 200 }), 1);
  assert.equal(zoomCrop(wide, centreCrop(wide), 0.5).zoom, 1);
  assert.equal(zoomCrop(wide, centreCrop(wide), 100).zoom, 1000 / 256);
});

test("keeps the square inside the picture, so the frame is always covered", () => {
  assert.deepEqual(clampCrop(wide, { x: 0, y: 0, zoom: 1 }), { x: 500, y: 500, zoom: 1 });
  assert.deepEqual(clampCrop(wide, { x: 9999, y: 9999, zoom: 2 }), { x: 1250, y: 750, zoom: 2 });
  for (const c of [{ x: -50, y: 2000, zoom: 3 }, { x: 1499, y: 1, zoom: 1.5 }]) {
    const r = sourceRect(wide, clampCrop(wide, c));
    assert.ok(r.x >= 0 && r.y >= 0 && r.x + r.width <= wide.width && r.y + r.height <= wide.height);
  }
});

test("moves the picture with the pointer, in the frame's pixels", () => {
  const start = centreCrop(wide);
  // A 400px frame shows 1000 pixels: dragging 100px right shows 250 pixels further left.
  assert.deepEqual(moveCrop(wide, start, 100, 0, 400), { x: 500, y: 500, zoom: 1 });
  // At zoom 1 the square fills the height, so it can't move up or down.
  assert.deepEqual(moveCrop(wide, start, 0, -80, 400), start);
  // Twice the zoom, half the distance.
  assert.deepEqual(moveCrop(wide, { x: 750, y: 500, zoom: 2 }, 100, 40, 400), { x: 625, y: 450, zoom: 2 });
});

test("zooms about the frame's centre, unless that would leave the picture", () => {
  assert.deepEqual(zoomCrop(wide, { x: 1000, y: 400, zoom: 1.5 }, 3), { x: 1000, y: 400, zoom: 3 });
  // Zooming out at an edge pulls the square back inside.
  assert.deepEqual(zoomCrop(wide, { x: 1400, y: 100, zoom: 3.5 }, 1), { x: 1000, y: 500, zoom: 1 });
});

test("places the picture so the frame shows the crop", () => {
  // The 1000-pixel square in a 400px frame inset by 24: 0.4 screen pixels a picture pixel.
  assert.deepEqual(placement(wide, centreCrop(wide), 400, 24), { x: 24 - 100, y: 24, width: 600, height: 400 });
  assert.deepEqual(placement(wide, { x: 1250, y: 750, zoom: 2 }, 400, 24), { x: 24 - 800, y: 24 - 400, width: 1200, height: 800 });
});

test("sends at most 512 pixels a side, and never scales up", () => {
  assert.equal(exportSide(wide, centreCrop(wide)), 512);
  assert.equal(exportSide({ width: 300, height: 200 }, { x: 150, y: 100, zoom: 1 }), 200);
  assert.equal(exportSide(wide, { x: 750, y: 500, zoom: 1000 / 256 }), 256);
});

test("sends PNG where the picture can be transparent", () => {
  assert.equal(exportType("image/png"), "image/png");
  assert.equal(exportType("image/webp"), "image/png");
  assert.equal(exportType("image/jpeg"), "image/jpeg");
});
