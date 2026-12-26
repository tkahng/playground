import type { UserInfoTokens } from "@/schema.types";
import { mockUserTokens } from "@/test/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const START = new Date("2026-01-01T12:00:00Z");
const LIFETIME_S = 900;
const RENEW = "/api/auth/refresh-token";
const DATA = "/api/data";

type Session = typeof import("../session");
type Handler = (request: Request) => Response | Promise<Response>;

let handlers: Record<string, Handler>;
let sent: { path: string; auth: string | null; body: string }[];
let issued: number;
let stops: (() => void)[];

function jwt(userId: string, id: number, expires: number) {
  const claims = { user_id: userId, id, exp: Math.floor(expires / 1000) };
  return `e30.${btoa(JSON.stringify(claims))}.sig`;
}

/** Tokens as the server issues them now. */
function issue(userId = "user-1"): UserInfoTokens {
  issued++;
  return {
    ...mockUserTokens,
    user: { ...mockUserTokens.user, id: userId },
    tokens: {
      access_token: jwt(userId, issued, Date.now() + LIFETIME_S * 1000),
      refresh_token: `refresh-${issued}`,
      expires_in: LIFETIME_S,
      token_type: "Bearer",
    },
  };
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), {
    status,
    headers: {
      "Content-Type": "application/json",
      Date: new Date().toUTCString(),
    },
  });
const problem = (status: number) => json(status, { status, detail: "refused" });

const saved = (): UserInfoTokens | null =>
  JSON.parse(localStorage.getItem("currentUser") ?? "null");
const save = (session: UserInfoTokens | null) =>
  localStorage.setItem("currentUser", JSON.stringify(session));
const count = (path: string) => sent.filter((r) => r.path === path).length;

/** Opens a tab: its own copy of the module, with the shared local storage. */
async function openTab({ fresh = true } = {}): Promise<Session> {
  vi.resetModules();
  const tab = await import("../session");
  tab.loadSession();
  if (fresh) stops.push(tab.keepSessionFresh());
  return tab;
}

/** Sends a request the way the API client does. */
const request = (tab: Session, token: string) =>
  tab.fetchWithSession(
    new Request(DATA, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}` },
      body: "content",
    }),
  );

beforeEach(() => {
  vi.useFakeTimers({ now: START });
  vi.spyOn(console, "error").mockImplementation(() => {});
  issued = 0;
  sent = [];
  stops = [];
  handlers = {
    [RENEW]: () => json(200, issue()),
    // Refuses expired tokens, as the server does.
    [DATA]: (r) => {
      const token = r.headers.get("Authorization")!.split(".")[1]!;
      return JSON.parse(atob(token)).exp * 1000 > Date.now()
        ? json(200, "data")
        : problem(401);
    },
  };
  const NodeRequest = globalThis.Request;
  vi.stubGlobal(
    "Request",
    class extends NodeRequest {
      constructor(input: RequestInfo | URL, init?: RequestInit) {
        super(
          typeof input === "string" ? new URL(input, location.origin) : input,
          init,
        );
      }
    },
  );
  vi.stubGlobal("fetch", async (input: RequestInfo, init?: RequestInit) => {
    const r = new Request(input, init);
    const path = new URL(r.url).pathname;
    sent.push({
      path,
      auth: r.headers.get("Authorization"),
      body: await r.clone().text(),
    });
    return handlers[path]!(r);
  });
  // One queue for all tabs, like the browser's.
  let queue: Promise<unknown> = Promise.resolve();
  vi.stubGlobal("navigator", {
    locks: {
      request: (_: string, run: () => Promise<unknown>) => {
        const result = queue.then(run);
        queue = result.catch(() => {});
        return result;
      },
    },
  });
});

afterEach(() => {
  stops.forEach((stop) => stop());
  localStorage.clear();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("a failed renewal", () => {
  it.each<[string, Handler]>([
    ["429", () => problem(429)],
    ["500", () => problem(500)],
    ["502 without a body", () => new Response(null, { status: 502, headers: { "Content-Length": "0" } })],
    ["network error", () => Promise.reject(new TypeError("Failed to fetch"))],
  ])("keeps the user signed in after a %s, and tries again", async (_, fail) => {
    const session = issue();
    save(session);
    const tab = await openTab();
    handlers[RENEW] = fail;
    await expect(tab.renewSession()).rejects.toThrow();
    expect(tab.getSession()).toEqual(session);
    expect(saved()).toEqual(session);

    handlers[RENEW] = () => json(200, issue());
    await vi.advanceTimersByTimeAsync(30_000);
    expect(count(RENEW)).toBe(2);
    expect(saved()?.tokens.refresh_token).toBe("refresh-2");
  });

  it("signs the user out after a 401, and stops", async () => {
    save(issue());
    const tab = await openTab();
    handlers[RENEW] = () => problem(401);
    await expect(tab.renewSession()).rejects.toThrow();
    expect(tab.getSession()).toBeNull();
    expect(saved()).toBeNull();
    await vi.advanceTimersByTimeAsync(3_600_000);
    expect(count(RENEW)).toBe(1);
  });
});

describe("an open tab", () => {
  it("renews before each token expires", async () => {
    save(issue());
    const tab = await openTab();
    await vi.advanceTimersByTimeAsync((LIFETIME_S - 61) * 1000);
    expect(count(RENEW)).toBe(0);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(count(RENEW)).toBe(1);
    expect(tab.getSession()).toEqual(saved());
    await vi.advanceTimersByTimeAsync((LIFETIME_S - 60) * 1000);
    expect(count(RENEW)).toBe(2);
  });

  it("renews when it wakes up with an expired token", async () => {
    save(issue());
    await openTab();
    vi.setSystemTime(START.getTime() + 11 * 3_600_000); // Timers don't run during sleep.
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(count(RENEW)).toBe(1);
  });

  it("doesn't renew all the time if its clock is wrong", async () => {
    save(issue());
    vi.setSystemTime(START.getTime() + 24 * 3_600_000);
    handlers[RENEW] = () => {
      const session = issue();
      session.tokens.access_token = jwt("user-1", issued, START.getTime());
      return json(200, session);
    };
    await openTab();
    await vi.advanceTimersByTimeAsync(600_000);
    expect(count(RENEW)).toBe(1);
  });
});

it("waits between renewals even if tokens expire at once", async () => {
  save(issue());
  handlers[RENEW] = () => {
    const session = issue();
    session.tokens.expires_in = 0;
    return json(200, session);
  };
  const tab = await openTab();
  await tab.renewSession();
  await vi.advanceTimersByTimeAsync(29_000);
  expect(count(RENEW)).toBe(1);
  await vi.advanceTimersByTimeAsync(1_000);
  expect(count(RENEW)).toBe(2);
});

describe("a request refused with a 401", () => {
  it("is repeated once with a new token", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);
    const response = await request(tab, old.tokens.access_token);
    expect(response.status).toBe(200);
    expect(sent.map((r) => r.path)).toEqual([DATA, RENEW, DATA]);
    expect(sent[2]).toMatchObject({
      auth: `Bearer ${saved()!.tokens.access_token}`,
      body: "content",
    });
  });

  it("is repeated when it was sent with plain fetch arguments", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);
    const response = await tab.fetchWithSession(DATA, {
      method: "POST",
      headers: { Authorization: `Bearer ${old.tokens.access_token}` },
      body: "content",
    });
    expect(response.status).toBe(200);
    expect(sent[2]?.body).toBe("content");
  });

  it("shares one renewal with other requests and tabs", async () => {
    const old = issue();
    save(old);
    const first = await openTab({ fresh: false });
    const second = await openTab({ fresh: false });
    vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);
    const token = old.tokens.access_token;
    const responses = await Promise.all(
      [first, first, first, second, second].map((tab) => request(tab, token)),
    );
    expect(responses.map((r) => r.status)).toEqual([200, 200, 200, 200, 200]);
    expect(count(RENEW)).toBe(1);
    expect(second.getSession()).toEqual(first.getSession());
    // A page can still hold the old token for a moment.
    expect((await request(first, token)).status).toBe(200);
    expect(count(RENEW)).toBe(1);
  });

  it("is not repeated if the renewal fails", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);
    handlers[RENEW] = () => problem(401);
    expect((await request(tab, old.tokens.access_token)).status).toBe(401);
    expect(count(DATA)).toBe(1);
    expect(tab.getSession()).toBeNull();
  });

  it("doesn't renew if the token has not expired", async () => {
    const session = issue();
    save(session);
    const tab = await openTab({ fresh: false });
    handlers[DATA] = () => problem(401);
    expect((await request(tab, session.tokens.access_token)).status).toBe(401);
    expect(sent).toHaveLength(1);
  });

  it("is never repeated as another account", async () => {
    const old = issue("user-1");
    save(old);
    const tab = await openTab({ fresh: false });
    vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);
    tab.setSession(issue("user-2"));
    expect((await request(tab, old.tokens.access_token)).status).toBe(401);
    expect(sent).toHaveLength(1);
  });
});

describe("a change in another tab", () => {
  it("is used when it is a renewal", async () => {
    save(issue());
    const tab = await openTab();
    const renewed = issue();
    save(renewed);
    window.dispatchEvent(new StorageEvent("storage", { key: "currentUser" }));
    expect(tab.getSession()).toEqual(renewed);
  });

  it.each<[string, () => UserInfoTokens | null]>([
    ["signs out", () => null],
    ["signs in as someone else", () => issue("user-2")],
  ])("is not overwritten by a renewal when it %s", async (_, change) => {
    save(issue());
    const tab = await openTab();
    const other = change();
    save(other);
    await tab.renewSession();
    expect(saved()).toEqual(other);
  });

  it("signing out during a renewal is kept", async () => {
    save(issue());
    const tab = await openTab();
    const renewal = tab.renewSession();
    tab.setSession(null);
    await expect(renewal).rejects.toThrow();
    expect(tab.getSession()).toBeNull();
    expect(saved()).toBeNull();
  });
});
