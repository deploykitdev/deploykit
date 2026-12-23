import assert from "node:assert/strict";
import { test } from "node:test";
import { limits } from "../../limits.gen.ts";
import { avatarHint, checkAvatar, checkConfirm, checkEmail, checkName, checkPassword, checkToken, passwordHint } from "./checks.ts";

test("a name needs more than spaces", () => {
  assert.deepEqual(checkName("Marta Reis"), {});
  assert.deepEqual(checkName(""), { name: "Enter your name." });
  assert.deepEqual(checkName("   "), { name: "Enter your name." });
});

test("a new email needs the address", () => {
  assert.deepEqual(checkEmail("marta@northwind.dev"), {});
  assert.deepEqual(checkEmail(" "), { email: "Enter your email address." });
});

test("a new password needs enough characters", () => {
  const long = "x".repeat(limits.passwordMin);
  assert.deepEqual(checkPassword(long), {});
  assert.deepEqual(checkPassword(""), { password: "Enter a new password." });
  assert.deepEqual(checkPassword(long.slice(1)), { password: passwordHint() });
  assert.equal(passwordHint(), `At least ${limits.passwordMin} characters.`);
});

test("counts a new password in characters", () => {
  // Each emoji is two UTF-16 units, so .length alone would let half as many through.
  assert.deepEqual(checkPassword("🔑".repeat(limits.passwordMin - 1)), { password: passwordHint() });
  assert.deepEqual(checkPassword("🔑".repeat(limits.passwordMin)), {});
});

test("confirming needs the current password, taken as typed", () => {
  assert.deepEqual(checkConfirm(""), { password: "Enter your current password." });
  assert.deepEqual(checkConfirm(" "), {});
});

test("a picture must be a JPEG, PNG or WebP within the limit", () => {
  const max = limits.avatarMaxMegabytes * 2 ** 20;
  for (const type of ["image/jpeg", "image/png", "image/webp"]) assert.deepEqual(checkAvatar({ type, size: max }), {});
  assert.deepEqual(checkAvatar({ type: "image/png", size: max + 1 }), { avatar: `Use a picture of at most ${limits.avatarMaxMegabytes} MB.` });
  // A file the browser can't type, such as one without an extension, is no picture to it either.
  for (const type of ["image/gif", "image/svg+xml", "application/pdf", ""]) {
    assert.deepEqual(checkAvatar({ type, size: 1 }), { avatar: "Use a JPEG, PNG or WebP picture." });
  }
  // The type is told first: a smaller file of the same kind won't do.
  assert.deepEqual(checkAvatar({ type: "image/gif", size: max + 1 }), { avatar: "Use a JPEG, PNG or WebP picture." });
  assert.equal(avatarHint(), `JPEG, PNG or WebP, up to ${limits.avatarMaxMegabytes} MB.`);
});

test("a token needs a name within the limit", () => {
  assert.deepEqual(checkToken("GitHub Actions deploy"), {});
  assert.deepEqual(checkToken("  "), { name: "Enter a name." });
  assert.deepEqual(checkToken("x".repeat(limits.accessTokenNameMax + 1)), {
    name: `Use at most ${limits.accessTokenNameMax} characters.`,
  });
  // Each emoji is two UTF-16 units, so .length alone would refuse half as many.
  assert.deepEqual(checkToken("🔑".repeat(limits.accessTokenNameMax)), {});
});
