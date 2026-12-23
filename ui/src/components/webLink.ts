export function isWebLink(href: string): boolean {
  return URL.canParse(href) && ["https:", "http:"].includes(new URL(href).protocol);
}
