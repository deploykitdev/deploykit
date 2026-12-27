import assert from "node:assert/strict";
import { test } from "node:test";
import type { Role } from "../../api.ts";
import { canChangeConnections, canChangeMember, canChangeOrganization, canChangeServers, canRemoveApps, canRemoveMember } from "./roles.ts";

const member = (id: string, role: Role) => ({ id, role });

test("owners and admins change the organization", () => {
  assert.equal(canChangeOrganization("owner"), true);
  assert.equal(canChangeOrganization("admin"), true);
  assert.equal(canChangeOrganization("member"), false);
});

test("owners and admins connect providers and make and delete servers", () => {
  for (const can of [canChangeConnections, canChangeServers]) {
    assert.equal(can("owner"), true);
    assert.equal(can("admin"), true);
    assert.equal(can("member"), false);
  }
});

test("owners and admins remove apps", () => {
  assert.equal(canRemoveApps("owner"), true);
  assert.equal(canRemoveApps("admin"), true);
  assert.equal(canRemoveApps("member"), false);
});

test("admins manage members, and only owners touch an owner", () => {
  const owner = member("a", "owner");
  const admin = member("b", "admin");
  const plain = member("c", "member");
  assert.equal(canChangeMember(plain, admin, "member"), false);
  assert.equal(canChangeMember(admin, plain, "admin"), true);
  assert.equal(canChangeMember(admin, plain, "owner"), false);
  assert.equal(canChangeMember(admin, owner, "admin"), false);
  assert.equal(canChangeMember(owner, plain, "owner"), true);
  assert.equal(canChangeMember(owner, member("d", "owner"), "member"), true);
});

test("anyone leaves, admins remove members, and only owners remove an owner", () => {
  const owner = member("a", "owner");
  const admin = member("b", "admin");
  const plain = member("c", "member");
  assert.equal(canRemoveMember(plain, plain), true);
  assert.equal(canRemoveMember(plain, admin), false);
  assert.equal(canRemoveMember(admin, plain), true);
  assert.equal(canRemoveMember(admin, owner), false);
  assert.equal(canRemoveMember(owner, member("d", "owner")), true);
});
