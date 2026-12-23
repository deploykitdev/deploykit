import assert from "node:assert/strict";
import { test } from "node:test";
import type { ServerOptions } from "../../api.ts";
import { limits } from "../../limits.gen.ts";
import { checkAddress, checkPort, checkServerName, defaultServerName } from "./checks.ts";
import { cheapestIn, memory, monthlyPrice, nearestSize, priceChange, recommendedSize, regionsWithSizes, sizeGroups, sizeIn } from "./sizes.ts";
import { inProgress } from "./status.ts";

test("a server's name is a hostname label", () => {
  assert.deepEqual(checkServerName("web-1"), {});
  assert.deepEqual(checkServerName("a".repeat(limits.serverNameMax)), {});
  assert.deepEqual(checkServerName(""), { name: "Enter a name." });
  assert.deepEqual(checkServerName("a".repeat(limits.serverNameMax + 1)), { name: `Use at most ${limits.serverNameMax} characters.` });
  for (const bad of ["Web-1", "web_1", "-web", "web-", "web 1", "wéb"]) {
    assert.ok(checkServerName(bad).name, bad);
  }
});

test("the default name follows the region and skips the names taken", () => {
  assert.equal(defaultServerName("fsn1", new Set()), "fsn1-1");
  assert.equal(defaultServerName("fsn1", new Set(["fsn1-1", "fsn1-2"])), "fsn1-3");
  assert.equal(defaultServerName("US_East", new Set()), "us-east-1");
  assert.equal(defaultServerName("--", new Set()), "server-1");
  const long = defaultServerName("a".repeat(100), new Set());
  assert.equal(long.length, limits.serverNameMax);
  for (const region of ["fsn1", "US_East", "--", "a".repeat(100), "x-".repeat(40)]) {
    assert.deepEqual(checkServerName(defaultServerName(region, new Set())), {}, region);
  }
});

const options: ServerOptions = {
  regions: [
    { id: "fsn1", name: "Falkenstein", country: "DE" },
    { id: "hil", name: "Hillsboro", country: "US" },
    { id: "sin", name: "Singapore", country: "SG" },
  ],
  sizes: [
    { id: "cx32", arch: "amd64", cpus: 4, memoryMb: 8192, diskGb: 80, regions: [{ region: "fsn1", monthlyPrice: "7.59" }] },
    {
      id: "cx22",
      arch: "amd64",
      cpus: 2,
      memoryMb: 4096,
      diskGb: 40,
      regions: [
        { region: "fsn1", monthlyPrice: "4.51" },
        { region: "hil", monthlyPrice: "5.10" },
      ],
    },
  ],
  currency: "EUR",
};

const arm = { id: "cax11", arch: "arm64", cpus: 2, memoryMb: 4096, diskGb: 40, regions: [{ region: "fsn1", monthlyPrice: "3.79" }] };
const soldOut = { id: "cx12", arch: "amd64", cpus: 1, memoryMb: 4096, diskGb: 20, regions: [{ region: "fsn1", monthlyPrice: "3.29", soldOut: true }, { region: "hil", monthlyPrice: "3.99" }] };
const full: ServerOptions = { ...options, sizes: [arm, soldOut, ...options.sizes] };

test("a region's sizes: in stock by architecture, then sold out, then those it never makes", () => {
  const fsn1 = sizeGroups(full, "fsn1");
  assert.deepEqual(
    fsn1.arches.map((g) => [g.arch, g.sizes.map((s) => s.id)]),
    [
      ["amd64", ["cx22", "cx32"]],
      ["arm64", ["cax11"]],
    ],
  );
  assert.deepEqual(fsn1.soldOut.map((s) => s.id), ["cx12"]);
  assert.deepEqual(fsn1.notMade, []);
  const hil = sizeGroups(full, "hil");
  assert.deepEqual(hil.arches.map((g) => g.arch), ["amd64"], "an architecture with nothing in stock has no group");
  assert.deepEqual(hil.notMade.map((s) => s.id), ["cax11", "cx32"]);
  assert.deepEqual(
    regionsWithSizes(full).map((r) => r.id),
    ["fsn1", "hil"],
  );
});

test("the recommended size is the cheapest amd64 in stock with 4 GB", () => {
  assert.equal(recommendedSize(full, "fsn1")?.id, "cx22");
  assert.equal(recommendedSize(full, "hil")?.id, "cx12", "in stock there");
  assert.equal(recommendedSize({ ...full, sizes: [arm] }, "fsn1")?.id, "cax11", "any architecture when there is no amd64");
});

test("a size a region can't make gives way to the cheapest at least as large", () => {
  const cx32 = options.sizes[0];
  assert.equal(nearestSize(full, cx32, "hil")?.id, "cx12", "nothing as large: the recommended one");
  assert.equal(nearestSize(full, soldOut, "fsn1")?.id, "cx22");
});

test("the person's size comes back in a region that has it", () => {
  const cx32 = options.sizes[0];
  assert.deepEqual(sizeIn(full, "hil", cx32), { size: soldOut, moved: cx32 });
  assert.deepEqual(sizeIn(full, "fsn1", cx32), { size: cx32 });
  assert.deepEqual(sizeIn(full, "hil", undefined), { size: soldOut }, "no choice of theirs: the recommended one");
});

test("prices: per region, the cheapest in stock, and the change between two", () => {
  const cx22 = options.sizes[1];
  assert.match(monthlyPrice(options, cx22, "hil") ?? "", /5\.10/);
  assert.equal(monthlyPrice(options, cx22, "sin"), undefined);
  assert.equal(monthlyPrice({ ...options, currency: undefined }, cx22, "fsn1"), undefined);
  assert.match(cheapestIn(full, "fsn1") ?? "", /3\.79/, "cx12 is sold out");
  assert.equal(cheapestIn(full, "sin"), undefined);
  const up = priceChange(full, cx22, "fsn1", cx22, "hil");
  assert.equal(up?.more, true);
  assert.match(up?.amount ?? "", /0\.59/);
  assert.equal(priceChange(full, cx22, "hil", cx22, "fsn1")?.more, false);
  assert.equal(priceChange(full, cx22, "fsn1", cx22, "fsn1"), undefined);
});

test("memory reads in GB when whole", () => {
  assert.equal(memory(options.sizes[1]), "4 GB");
  assert.equal(memory({ ...options.sizes[1], memoryMb: 1536 }), "1536 MB");
});

test("creating, starting and deleting are still in progress", () => {
  assert.deepEqual((["creating", "starting", "running", "failed", "deleting"] as const).filter(inProgress), ["creating", "starting", "deleting"]);
});

test("a brought server's address is one IP address, or none", () => {
  for (const good of ["", "203.0.113.10", "0.0.0.0", "2001:db8::1", "::1", "2001:db8:0:0:0:0:0:1", "::ffff:192.0.2.1"]) {
    assert.equal(checkAddress(good), undefined, good);
  }
  for (const bad of ["203.0.113", "203.0.113.256", "203.0.113.010", "example.com", "203.0.113.10:22", "[2001:db8::1]", "2001:db8::1/64", "2001:::1", "1.2.3.4 "]) {
    assert.equal(checkAddress(bad), "Enter an IPv4 or IPv6 address, such as 203.0.113.10.", bad);
  }
});

test("a port is a whole number from 1 to 65535", () => {
  assert.equal(checkPort("22"), undefined);
  assert.equal(checkPort("65535"), undefined);
  assert.equal(checkPort(""), "Enter a port.");
  for (const bad of ["0", "65536", "22.5", "-1", "ssh"]) {
    assert.equal(checkPort(bad), "Use a port from 1 to 65535.", bad);
  }
});
