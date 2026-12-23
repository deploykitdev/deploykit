// A crop is a square of the picture, in its own pixels, shown in a square frame
// on screen; it never leaves the picture, so the frame is always covered.

export type Size = { width: number; height: number };

/**
 * Crop is a square of a picture: its centre, in the picture's pixels, and
 * how far it is zoomed in. At zoom 1 its side is the picture's shortest.
 */
export type Crop = { x: number; y: number; zoom: number };

export type Rect = { x: number; y: number; width: number; height: number };

// The server keeps a 256px square. Zooming in further than that many of
// the picture's pixels would only blur it, and 8× finds a face in a crowd.
const keptSide = 256;
const zoomLimit = 8;

/** exportMax is the largest square sent: twice what the server keeps, so its own scaling has pixels to spare. */
export const exportMax = 512;

/** centreCrop is where a crop starts, and what the server takes from a picture it isn't given a square of: the central square, filling the frame. */
export function centreCrop(p: Size): Crop {
  return { x: p.width / 2, y: p.height / 2, zoom: 1 };
}

/** maxZoom is how far p can be zoomed in: 1 for a picture too small to zoom at all. */
export function maxZoom(p: Size): number {
  return Math.min(zoomLimit, Math.max(1, Math.min(p.width, p.height) / keptSide));
}

/** cropSide is the side of the square at zoom, in the picture's pixels. */
export function cropSide(p: Size, zoom: number): number {
  return Math.min(p.width, p.height) / zoom;
}

export function clampCrop(p: Size, c: Crop): Crop {
  const zoom = Math.min(maxZoom(p), Math.max(1, c.zoom));
  const half = cropSide(p, zoom) / 2;
  return {
    x: Math.min(p.width - half, Math.max(half, c.x)),
    y: Math.min(p.height - half, Math.max(half, c.y)),
    zoom,
  };
}

/** sourceRect is the square of p that c keeps, in p's pixels. */
export function sourceRect(p: Size, c: Crop): Rect {
  const side = cropSide(p, c.zoom);
  return { x: c.x - side / 2, y: c.y - side / 2, width: side, height: side };
}

/**
 * moveCrop moves the picture by dx and dy screen pixels under a frame
 * frame pixels wide: the square moves the other way, by as many of the
 * picture's pixels as the frame shows in that distance.
 */
export function moveCrop(p: Size, c: Crop, dx: number, dy: number, frame: number): Crop {
  const scale = cropSide(p, c.zoom) / frame;
  return clampCrop(p, { ...c, x: c.x - dx * scale, y: c.y - dy * scale });
}

/** zoomCrop zooms c to zoom about the frame's centre, which stays on the same point of the picture where it can. */
export function zoomCrop(p: Size, c: Crop, zoom: number): Crop {
  return clampCrop(p, { ...c, zoom });
}

/**
 * placement is where the whole picture is drawn on a stage whose frame is
 * frame pixels wide and inset by margin, so the frame shows c.
 */
export function placement(p: Size, c: Crop, frame: number, margin: number): Rect {
  const r = sourceRect(p, c);
  const scale = frame / r.width;
  return { x: margin - r.x * scale, y: margin - r.y * scale, width: p.width * scale, height: p.height * scale };
}

/** exportSide is the side of the square sent for c: exportMax, or fewer when the square has fewer pixels, never scaled up. */
export function exportSide(p: Size, c: Crop): number {
  return Math.min(exportMax, Math.round(cropSide(p, c.zoom)));
}

/** exportType is the type to send a square of a picture of type as: PNG where it can be transparent, JPEG otherwise. */
export function exportType(type: string): "image/png" | "image/jpeg" {
  return type === "image/png" || type === "image/webp" ? "image/png" : "image/jpeg";
}
