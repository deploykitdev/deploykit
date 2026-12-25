export const hours = Array.from({ length: 24 }, (_, h) => `${String(h).padStart(2, "0")}:00`);
export const hourTitles = hours.map((h, i) => `${h}–${hours[(i + 1) % 24]}`);
