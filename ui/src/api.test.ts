import assert from "node:assert/strict";
import { test } from "node:test";
import { api, ApiError, formErrors, refusal, setConfirmer } from "./api.ts";

test("reads the API's refusal", () => {
  const err = refusal(400, {
    error: {
      code: "invalid",
      message: "Check the fields below.",
      fields: {
        name: [{ code: "required", message: "Enter a name." }],
        password: [{ code: "too_short", message: "Use at least 12 characters.", params: { min: 12 } }],
      },
    },
  });
  assert.equal(err.status, 400);
  assert.equal(err.code, "invalid");
  assert.equal(err.message, "Check the fields below.");
  assert.deepEqual(err.params, {});
  assert.deepEqual(err.fields, {
    name: [{ code: "required", message: "Enter a name." }],
    password: [{ code: "too_short", message: "Use at least 12 characters.", params: { min: 12 } }],
  });

  const limited = refusal(429, { error: { code: "too_many_requests", message: "Too many attempts. Try again in 42 seconds.", params: { seconds: 42 } } });
  assert.equal(limited.code, "too_many_requests");
  assert.deepEqual(limited.params, { seconds: 42 });
  assert.deepEqual(limited.fields, {});
});

test("says the request failed when the refusal can't be read", () => {
  for (const data of [null, "nope", { error: "A string." }, { error: { code: "invalid" } }]) {
    const err = refusal(500, data);
    assert.equal(err.message, "Request failed (500).");
    assert.equal(err.code, "");
  }
});

const keys = ["name", "email", "password"] as const;

test("formErrors puts each field's first message under it", () => {
  const err = new ApiError(400, "Check the fields below.", {
    code: "invalid",
    fields: {
      name: [{ code: "required", message: "Enter a name." }],
      password: [
        { code: "too_short", message: "Use at least 12 characters.", params: { min: 12 } },
        { code: "invalid", message: "Use something else." },
      ],
    },
  });
  assert.deepEqual(formErrors(err, keys), {
    fields: { name: "Enter a name.", password: "Use at least 12 characters." },
    alert: null,
  });
});

test("formErrors alerts with the error's own message when it has no fields", () => {
  const err = new ApiError(429, "Too many attempts.", { code: "too_many_requests" });
  assert.deepEqual(formErrors(err, keys), { fields: {}, alert: err });
  const empty = new ApiError(400, "Check the fields below.", { code: "invalid", fields: { name: [] } });
  assert.deepEqual(formErrors(empty, keys), { fields: {}, alert: empty });
});

test("formErrors alerts with the messages of fields the form doesn't show", () => {
  const err = new ApiError(400, "Check the fields below.", {
    code: "invalid",
    fields: {
      email: [{ code: "invalid", message: "Enter an email address." }],
      organization: [{ code: "too_long", message: "Use at most 100 characters.", params: { max: 100 } }],
      "env.3.name": [
        { code: "required", message: "Enter a name." },
        { code: "required", message: "Enter a name." },
      ],
    },
  });
  const { fields, alert } = formErrors(err, keys);
  assert.deepEqual(fields, { email: "Enter an email address." });
  assert.ok(alert instanceof ApiError);
  assert.equal(alert.message, "Use at most 100 characters. Enter a name.");
  assert.equal(alert.status, 400);
  assert.equal(alert.code, "invalid");
  assert.deepEqual(alert.fields, {});
});

test("formErrors has nothing to show without an error", () => {
  assert.deepEqual(formErrors(null, keys), { fields: {}, alert: null });
});

test("an unconfirmed refusal asks once, then sends the request again", async () => {
  const sent: string[] = [];
  let confirmed = false;
  globalThis.fetch = (async (input: string | URL | Request) => {
    sent.push(String(input));
    if (!confirmed) return Response.json({ error: { code: "unconfirmed", message: "Confirm it's you to continue." } }, { status: 403 });
    return new Response(null, { status: 204 });
  }) as typeof fetch;
  let asked = 0;
  const unset = setConfirmer(async () => {
    asked++;
    await new Promise((resolve) => setTimeout(resolve, 10));
    confirmed = true;
    return true;
  });
  try {
    await Promise.all([api.changePassword("a new and longer passphrase"), api.changeEmail("jo@example.com")]);
    assert.equal(asked, 1);
    assert.equal(sent.length, 4);
  } finally {
    unset();
  }
});

test("an unconfirmed refusal stands when the user doesn't confirm", async () => {
  let sent = 0;
  globalThis.fetch = (async () => {
    sent++;
    return Response.json({ error: { code: "unconfirmed", message: "Confirm it's you to continue." } }, { status: 403 });
  }) as typeof fetch;
  const unset = setConfirmer(async () => false);
  try {
    await assert.rejects(api.changePassword("a new and longer passphrase"), (err: unknown) => err instanceof ApiError && err.code === "unconfirmed");
    assert.equal(sent, 1);
  } finally {
    unset();
  }
});

test("still unconfirmed after confirming is refused, and the resent request keeps its body", async () => {
  const bodies: unknown[] = [];
  globalThis.fetch = (async (_: string | URL | Request, init?: RequestInit) => {
    bodies.push(init?.body);
    if (bodies.length === 5) return new Response(null, { status: 204 });
    return Response.json({ error: { code: "unconfirmed", message: "Confirm it's you to continue." } }, { status: 403 });
  }) as typeof fetch;
  const unset = setConfirmer(async () => true);
  try {
    await assert.rejects(api.changeEmail("jo@example.com"), (err: unknown) => err instanceof ApiError && err.code === "unconfirmed");
    assert.deepEqual(bodies, ['{"email":"jo@example.com"}', '{"email":"jo@example.com"}']);
  } finally {
    unset();
  }
});

test("a request sends its body as JSON, a picture as its bytes, and gives back the answer", async () => {
  const user = { id: "usr_01mabt5jfdech9m6nvhttyyg1b", name: "Jo" };
  const sent: { method?: string; url: string; headers?: HeadersInit; body?: BodyInit | null }[] = [];
  globalThis.fetch = (async (input: string | URL | Request, init?: RequestInit) => {
    sent.push({ method: init?.method, url: String(input), headers: init?.headers, body: init?.body });
    return Response.json(user);
  }) as typeof fetch;
  const picture = new Blob(["pixels"], { type: "image/png" });
  assert.deepEqual(await api.updateUser("Jo"), user);
  await api.setAvatar(picture);
  assert.deepEqual(sent[0], { method: "PATCH", url: "/api/user", headers: { "Content-Type": "application/json" }, body: '{"name":"Jo"}' });
  assert.equal(sent[1].body, picture);
  assert.equal(sent[1].headers, undefined);
});

test("an accepted request may have no body", async () => {
  const sent: { method: string; url: string }[] = [];
  globalThis.fetch = (async (input: string | URL | Request, init?: RequestInit) => {
    sent.push({ method: init?.method ?? "GET", url: String(input) });
    return new Response(null, { status: 202 });
  }) as typeof fetch;
  assert.equal(await api.upgradeAgent("org_01mabt5jfdech9m6nvhttyyg1b", "srv_01mabt5jjjev4rjy9xrjq2nbqg"), undefined);
  assert.deepEqual(sent, [{ method: "POST", url: "/api/organizations/org_01mabt5jfdech9m6nvhttyyg1b/servers/srv_01mabt5jjjev4rjy9xrjq2nbqg/upgrade" }]);
});

test("a refusal with no body is still a refusal", async () => {
  globalThis.fetch = (async () => new Response(null, { status: 409 })) as typeof fetch;
  await assert.rejects(api.upgradeAgent("org_01mabt5jfdech9m6nvhttyyg1b", "srv_01mabt5jjjev4rjy9xrjq2nbqg"), (err: unknown) => err instanceof ApiError && err.status === 409);
});
