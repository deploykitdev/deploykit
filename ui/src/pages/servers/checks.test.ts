import assert from "node:assert/strict";
import { test } from "node:test";
import { limits } from "../../limits.gen.ts";
import { checkAddress, checkPort, checkServerName, defaultServerName } from "./checks.ts";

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

test("a brought server's address is one IP address, or none", () => {
  for (const good of ["", "203.0.113.10", "203.0.113.255", "8.8.8.8", "0.0.0.0", "2001:db8::1", "::1", "2001:db8:0:0:0:0:0:1", "::ffff:192.0.2.1"]) {
    assert.equal(checkAddress(good), undefined, good);
  }
  for (const bad of ["203.0.113", "203.0.113.256", "203.0.113.010", "example.com", "203.0.113.10:22", "[2001:db8::1]", "2001:db8::1/64", "2001:::1", "1.2.3.4 "]) {
    assert.equal(checkAddress(bad), "Enter an IPv4 or IPv6 address, such as 203.0.113.10.", bad);
  }
});

test("a port is a whole number from 1 to 65535", () => {
  assert.equal(checkPort("1"), undefined);
  assert.equal(checkPort("22"), undefined);
  assert.equal(checkPort("65535"), undefined);
  assert.equal(checkPort(""), "Enter a port.");
  for (const bad of ["0", "65536", "22.5", "-1", "ssh"]) {
    assert.equal(checkPort(bad), "Use a port from 1 to 65535.", bad);
  }
});
