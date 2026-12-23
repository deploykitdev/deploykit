export function asTerminalShows(code: string): string {
  const letters = code.replace(/[\s-]/g, "").toUpperCase();
  return `${letters.slice(0, 4)}-${letters.slice(4)}`;
}
