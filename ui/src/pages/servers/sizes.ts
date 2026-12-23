import type { Region, ServerOptions, Size, SizeRegion } from "../../api.ts";
import { locale, t } from "../../lang/index.ts";

function at(size: Size, region: string): SizeRegion | undefined {
  return size.regions.find((r) => r.region === region);
}

export function madeIn(size: Size, region: string): boolean {
  return at(size, region) !== undefined;
}

export function inStock(size: Size, region: string): boolean {
  const sr = at(size, region);
  return sr !== undefined && !sr.soldOut;
}

function amount(size: Size, region: string): number {
  const n = Number(at(size, region)?.monthlyPrice ?? 0);
  return Number.isFinite(n) ? n : 0;
}

function bySize(a: Size, b: Size): number {
  return a.cpus - b.cpus || a.memoryMb - b.memoryMb || a.diskGb - b.diskGb || a.id.localeCompare(b.id);
}

function byPrice(region: string) {
  return (a: Size, b: Size) => amount(a, region) - amount(b, region) || bySize(a, b);
}

export function regionsWithSizes(options: ServerOptions): Region[] {
  return options.regions.filter((r) => options.sizes.some((s) => madeIn(s, r.id)));
}

export type SizeGroups = {
  arches: { arch: string; sizes: Size[] }[];
  soldOut: Size[];
  notMade: Size[];
};

export function sizeGroups(options: ServerOptions, region: string): SizeGroups {
  const sorted = [...options.sizes].sort(byPrice(region));
  const arches = [...new Set(sorted.map((s) => s.arch))].sort((a, b) => Number(a !== "amd64") - Number(b !== "amd64") || a.localeCompare(b));
  return {
    arches: arches.map((arch) => ({ arch, sizes: sorted.filter((s) => s.arch === arch && inStock(s, region)) })).filter((g) => g.sizes.length > 0),
    soldOut: sorted.filter((s) => madeIn(s, region) && !inStock(s, region)),
    notMade: options.sizes.filter((s) => !madeIn(s, region)).sort(bySize),
  };
}

export function recommendedSize(options: ServerOptions, region: string): Size | undefined {
  const here = options.sizes.filter((s) => inStock(s, region)).sort(byPrice(region));
  const roomy = here.filter((s) => s.memoryMb >= 4096);
  return roomy.find((s) => s.arch === "amd64") ?? roomy[0] ?? here[0];
}

export function nearestSize(options: ServerOptions, from: Size, region: string): Size | undefined {
  return (
    options.sizes
      .filter((s) => inStock(s, region) && s.arch === from.arch && s.cpus >= from.cpus && s.memoryMb >= from.memoryMb)
      .sort(byPrice(region))[0] ?? recommendedSize(options, region)
  );
}

export function sizeIn(options: ServerOptions, region: string, wanted: Size | undefined): { size?: Size; moved?: Size } {
  if (!wanted) return { size: recommendedSize(options, region) };
  if (inStock(wanted, region)) return { size: wanted };
  return { size: nearestSize(options, wanted, region), moved: wanted };
}

export function cheapestIn(options: ServerOptions, region: string): string | undefined {
  const cheapest = options.sizes.filter((s) => inStock(s, region)).sort(byPrice(region))[0];
  return cheapest && monthlyPrice(options, cheapest, region);
}

export function monthlyPrice(options: ServerOptions, size: Size, region: string): string | undefined {
  const price = at(size, region)?.monthlyPrice;
  if (!price || !options.currency) return undefined;
  const n = Number(price);
  if (!Number.isFinite(n)) return undefined;
  return formatMoney(n, options.currency);
}

export function priceChange(options: ServerOptions, from: Size, fromRegion: string, to: Size, toRegion: string): { amount: string; more: boolean } | undefined {
  const a = at(from, fromRegion)?.monthlyPrice;
  const b = at(to, toRegion)?.monthlyPrice;
  if (!a || !b || !options.currency) return undefined;
  const diff = Math.round((Number(b) - Number(a)) * 100) / 100;
  if (!Number.isFinite(diff) || diff === 0) return undefined;
  return { amount: formatMoney(Math.abs(diff), options.currency), more: diff > 0 };
}

function formatMoney(n: number, currency: string): string {
  return new Intl.NumberFormat(locale(), { style: "currency", currency }).format(n);
}

export function archName(arch: string): string {
  return arch === "amd64" ? "x86" : arch === "arm64" ? "Arm" : arch;
}

export function memory(size: Size): string {
  return size.memoryMb % 1024 === 0 ? t("{n} GB", { n: size.memoryMb / 1024 }) : t("{n} MB", { n: size.memoryMb });
}

/** regionName is where a region is: "Falkenstein, Germany". */
export function regionName(region: Region): string {
  const country = countryName(region);
  return country ? t("{city}, {country}", { city: region.name, country }) : region.name;
}

export function countryName(region: Region): string | undefined {
  if (!region.country) return undefined;
  try {
    return new Intl.DisplayNames([locale()], { type: "region" }).of(region.country) ?? region.country;
  } catch {
    // Not a code Intl knows; the code itself still says where.
    return region.country;
  }
}
