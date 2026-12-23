import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from "react";
import { formErrors, type ApiError } from "../../api";
import { IconButton } from "../../components/Button";
import { cx } from "../../components/cx";
import { Dialog } from "../../components/Dialog";
import { ZoomInIcon, ZoomOutIcon } from "../../components/icons";
import { t } from "../../lang";
import { FormAlert } from "./AccountPage";
import { centreCrop, clampCrop, exportSide, exportType, maxZoom, moveCrop, placement, sourceRect, zoomCrop, type Crop, type Size } from "./crop";

/** CropPicture is a decoded picture, upright, to crop. */
export type CropPicture = Size & { source: CanvasImageSource };

export type CropState = {
  picture: CropPicture;
  /** Where the square starts; the central one, filling the frame, when left out. */
  initial?: Crop;
  onConfirm?: (crop: Crop) => void;
  onCancel?: () => void;
};

// A zoom button or key zooms by this factor; an arrow key moves the picture
// this many screen pixels.
const zoomStep = 1.25;
const keyStep = 8;

export function CropDialog({
  crop: state,
  actionLabel,
  busy,
  error,
  finalFocus,
}: {
  crop: CropState;
  actionLabel: string;
  busy?: boolean;
  error?: ApiError | null;
  /** The button that chose the file: choosing one opens the dialog, so focus returns there. */
  finalFocus?: RefObject<HTMLElement | null>;
}) {
  const { picture } = state;
  const [crop, setCrop] = useState(() => clampCrop(picture, state.initial ?? centreCrop(picture)));
  const change = (update: (c: Crop) => Crop) => !busy && setCrop(update);
  const zoomBy = (factor: number) => change((c) => zoomCrop(picture, c, c.zoom * factor));
  return (
    <Dialog
      open
      onOpenChange={(open) => !open && state.onCancel?.()}
      title={t("Crop your picture")}
      description={t("Drag to move, and pinch or scroll to zoom.")}
      actionLabel={actionLabel}
      onAction={() => state.onConfirm?.(crop)}
      busy={busy}
      finalFocus={finalFocus}
    >
      {/* Field errors too: the dialog has no field to put them under. */}
      <FormAlert error={formErrors(error, []).alert} />
      <CropStage picture={picture} crop={crop} onChange={change} zoomBy={zoomBy} />
      <div className="flex justify-center gap-2">
        <IconButton icon={ZoomOutIcon} label={t("Zoom out")} disabled={crop.zoom <= 1} onClick={() => zoomBy(1 / zoomStep)} />
        <IconButton icon={ZoomInIcon} label={t("Zoom in")} disabled={crop.zoom >= maxZoom(picture)} onClick={() => zoomBy(zoomStep)} />
      </div>
    </Dialog>
  );
}

type Point = { x: number; y: number };

function CropStage({
  picture,
  crop,
  onChange,
  zoomBy,
}: {
  picture: CropPicture;
  crop: Crop;
  onChange: (update: (c: Crop) => Crop) => void;
  zoomBy: (factor: number) => void;
}) {
  const stage = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const pointers = useRef(new Map<number, Point>());
  const helpId = useId();
  const [size, setSize] = useState(0);
  const margin = size >= 320 ? 24 : 16;
  const frame = size - 2 * margin;

  useLayoutEffect(() => {
    const el = stage.current;
    if (!el) return;
    setSize(el.clientWidth);
    const observer = new ResizeObserver(() => setSize(el.clientWidth));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  // Drawn scaled to the stage's own pixels, so even a 48-megapixel photo
  // costs one scaled draw a change.
  useLayoutEffect(() => {
    const el = canvas.current;
    const ctx = el?.getContext("2d");
    if (!el || !ctx || frame <= 0) return;
    const ratio = window.devicePixelRatio || 1;
    const side = Math.round(size * ratio);
    if (el.width !== side) el.width = el.height = side;
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.clearRect(0, 0, size, size);
    ctx.imageSmoothingQuality = "high";
    const r = placement(picture, crop, frame, margin);
    ctx.drawImage(picture.source, r.x, r.y, r.width, r.height);
  }, [picture, crop, size, frame, margin]);

  // The wheel, and a trackpad's pinch, which arrives as a wheel with
  // ctrlKey. Bound by hand, since React's wheel listener can't stop the
  // page scrolling.
  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    function wheel(e: WheelEvent) {
      e.preventDefault();
      const delta = e.deltaY * (e.deltaMode === 1 ? 16 : 1);
      zoomBy(Math.exp(-delta * (e.ctrlKey ? 0.01 : 0.002)));
    }
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [zoomBy]);

  function down(e: PointerEvent<HTMLDivElement>) {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
  }

  function move(e: PointerEvent<HTMLDivElement>) {
    const held = pointers.current;
    const last = held.get(e.pointerId);
    if (!last || frame <= 0) return;
    const [a0, b0] = [...held.values()];
    held.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const [a1, b1] = [...held.values()];
    if (!b0 || !b1) {
      onChange((c) => moveCrop(picture, c, e.clientX - last.x, e.clientY - last.y, frame));
      return;
    }
    const spread = distance(a1, b1) / (distance(a0, b0) || 1);
    const dx = (a1.x + b1.x - a0.x - b0.x) / 2;
    const dy = (a1.y + b1.y - a0.y - b0.y) / 2;
    onChange((c) => moveCrop(picture, zoomCrop(picture, c, c.zoom * spread), dx, dy, frame));
  }

  function up(e: PointerEvent<HTMLDivElement>) {
    pointers.current.delete(e.pointerId);
  }

  function key(e: KeyboardEvent<HTMLDivElement>) {
    const arrows: Record<string, Point> = {
      ArrowLeft: { x: -keyStep, y: 0 },
      ArrowRight: { x: keyStep, y: 0 },
      ArrowUp: { x: 0, y: -keyStep },
      ArrowDown: { x: 0, y: keyStep },
    };
    const arrow = arrows[e.key];
    if (arrow) onChange((c) => moveCrop(picture, c, arrow.x, arrow.y, frame));
    else if (e.key === "+" || e.key === "=") zoomBy(zoomStep);
    else if (e.key === "-" || e.key === "_") zoomBy(1 / zoomStep);
    else return;
    e.preventDefault();
  }

  return (
    <div
      ref={stage}
      // The dialog's field: focus starts here, and the keys reach it past a screen reader.
      data-dialog-field=""
      tabIndex={0}
      role="application"
      aria-label={t("Your picture")}
      aria-describedby={helpId}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={up}
      onKeyDown={key}
      className="focus-ring relative mx-auto aspect-square w-[min(100%,max(12rem,calc(100dvh-16.5rem)))] cursor-grab touch-none select-none overflow-hidden rounded-lg bg-inset active:cursor-grabbing"
    >
      <canvas ref={canvas} aria-hidden className="absolute inset-0 size-full" />
      {/* The circle every avatar is cut to, in a white line, with what lies
          outside it dimmed: it lies on a picture, not on the interface, so
          it is the same on both themes. */}
      <div
        aria-hidden
        className={cx(
          "pointer-events-none absolute rounded-full shadow-[0_0_0_100vmax_rgb(0_0_0/0.5)] outline outline-white/80",
          margin === 24 ? "inset-6" : "inset-4",
        )}
      />
      <span id={helpId} className="sr-only">
        {t("Arrow keys move it, and plus and minus zoom.")}
      </span>
    </div>
  );
}

function distance(a: Point, b: Point) {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

/** decodePicture decodes file upright, as the server will, or gives null when the browser can't. */
export async function decodePicture(file: Blob): Promise<CropPicture | null> {
  try {
    const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
    return { source: bitmap, width: bitmap.width, height: bitmap.height };
  } catch {
    return null;
  }
}

export function releasePicture(picture: CropPicture) {
  if (picture.source instanceof ImageBitmap) picture.source.close();
}

/** exportCrop draws the square crop keeps to send, as a picture of type would best go, or gives null when the browser can't. */
export function exportCrop(picture: CropPicture, crop: Crop, type: string): Promise<Blob | null> {
  const r = sourceRect(picture, crop);
  const side = exportSide(picture, crop);
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = side;
  const ctx = canvas.getContext("2d");
  if (!ctx) return Promise.resolve(null);
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(picture.source, r.x, r.y, r.width, r.height, 0, 0, side, side);
  return new Promise((resolve) => canvas.toBlob(resolve, exportType(type), 0.92));
}
