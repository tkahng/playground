import type { UserInfoTokens } from "@/schema.types";
import { mockUserTokens } from "@/test/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// session.ts keeps people signed in: it renews tokens before they expire, repeats requests that
// were refused for an expired token, and shares all of this between tabs. These tests run it
// against a fake server, with fake time and one local storage for all tabs.
//
// Most tests follow the same steps: save a session, open a tab, let time pass or send a
// request, then check what was sent and who is signed in.

const START = new Date("2026-01-01T12:00:00Z");
const LIFETIME_S = 900;
const RENEW = "/api/auth/refresh-token";
const DATA = "/api/data";
const PASSWORD = "/api/auth/password-reset";

type Session = typeof import("../session");
type Handler = (request: Request) => Response | Promise<Response>;

/** The fake server: what it answers on each path. A test replaces a handler to make it fail. */
let handlers: Record<string, Handler>;
/** Every request the server received, in order. */
let sent: { path: string; auth: string | null; body: string }[];
/** How many tokens were issued. It makes each one different: refresh-1, refresh-2, ... */
let issued: number;
/** Stops the timers of the tabs that a test opened. */
let stops: (() => void)[];

/** An access token with the claims that session.ts reads. Nothing checks its signature. */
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
/** An error as the API sends it. */
const problem = (status: number) => json(status, { status, detail: "refused" });

// The session in local storage, which all tabs share. tab.getSession() is one tab's own copy.
const saved = (): UserInfoTokens | null =>
  JSON.parse(localStorage.getItem("currentUser") ?? "null");
const save = (session: UserInfoTokens | null) =>
  localStorage.setItem("currentUser", JSON.stringify(session));
/** How many requests the server received on a path. */
const count = (path: string) => sent.filter((r) => r.path === path).length;

/**
 * Opens a tab. Each tab gets its own copy of the module, as in a browser, but they share local
 * storage. With fresh: false the tab doesn't renew by itself, so a test sees only the renewals
 * that its own requests cause.
 */
async function openTab({ fresh = true } = {}): Promise<Session> {
  vi.resetModules();
  const tab = await import("../session");
  tab.loadSession();
  if (fresh) stops.push(tab.keepSessionFresh());
  return tab;
}

/** Moves the clock to the moment the first access token expires, without running timers. */
const expireToken = () =>
  vi.setSystemTime(START.getTime() + LIFETIME_S * 1000);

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

  // Node refuses relative URLs such as "/api/data", which work in a browser.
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

  // Records each request, then lets the fake server answer it.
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

  // The browser's lock, which lets one tab renew at a time. Each caller waits here until the
  // one before it has finished. All tabs use this same queue.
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

// Only a 401 means that the session is over. Any other failure can be brief, and signing
// people out for it would be wrong.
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

    // The renewal fails, but this tab and local storage still have the session.
    handlers[RENEW] = fail;
    await expect(tab.renewSession()).rejects.toThrow();
    expect(tab.getSession()).toEqual(session);
    expect(saved()).toEqual(session);

    // The server works again. The tab tries once more by itself, 30 seconds later.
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

    // An hour later the tab has not asked again.
    await vi.advanceTimersByTimeAsync(3_600_000);
    expect(count(RENEW)).toBe(1);
  });
});

// A tab that is left open renews by itself, so its requests never meet an expired token.
describe("an open tab", () => {
  it("renews before each token expires", async () => {
    save(issue());
    const tab = await openTab();

    // It waits until exactly one minute before the token expires.
    await vi.advanceTimersByTimeAsync((LIFETIME_S - 61) * 1000);
    expect(count(RENEW)).toBe(0);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(count(RENEW)).toBe(1);
    expect(tab.getSession()).toEqual(saved());

    // It does the same for the new token.
    await vi.advanceTimersByTimeAsync((LIFETIME_S - 60) * 1000);
    expect(count(RENEW)).toBe(2);
  });

  it("renews when it wakes up with an expired token", async () => {
    save(issue());
    await openTab();

    // The computer sleeps for 11 hours. Setting the clock runs no timers, just like sleep.
    vi.setSystemTime(START.getTime() + 11 * 3_600_000);
    expect(count(RENEW)).toBe(0);

    // The browser sends this event when the user comes back to the tab.
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(count(RENEW)).toBe(1);
  });

  // By a clock that is a day ahead, every new token has already expired. So the tab must plan
  // the next renewal from when the token arrived, and not from the expiry time inside it.
  it("renews on schedule if its clock is wrong", async () => {
    save(issue());
    vi.setSystemTime(START.getTime() + 24 * 3_600_000);
    handlers[RENEW] = () => {
      const session = issue();
      session.tokens.access_token = jwt("user-1", issued, START.getTime());
      return json(200, session);
    };

    // The saved token looks expired, so the tab renews when it opens.
    await openTab();
    await vi.advanceTimersByTimeAsync(0);
    expect(count(RENEW)).toBe(1);

    // After that it waits until a minute before the new token expires, as with a right clock.
    await vi.advanceTimersByTimeAsync((LIFETIME_S - 61) * 1000);
    expect(count(RENEW)).toBe(1);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(count(RENEW)).toBe(2);
  });
});

// The shortest wait is 30 seconds. Without it, a server set to very short lifetimes would get
// a constant stream of renewals from every open tab.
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

// A request can still meet an expired token, for example just after a computer wakes up. The
// user shouldn't notice: the session is renewed and the request is sent again.
describe("a request refused with a 401", () => {
  it("is repeated once with a new token", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    expireToken();

    const response = await request(tab, old.tokens.access_token);
    expect(response.status).toBe(200);
    expect(sent.map((r) => r.path)).toEqual([DATA, RENEW, DATA]);
    // The second attempt has the new token and the same content.
    expect(sent[2]).toMatchObject({
      auth: `Bearer ${saved()!.tokens.access_token}`,
      body: "content",
    });
  });

  // The blog and media pages call fetch with a URL and options, not with a Request.
  it("is repeated when it was sent with plain fetch arguments", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    expireToken();

    const response = await tab.fetchWithSession(DATA, {
      method: "POST",
      headers: { Authorization: `Bearer ${old.tokens.access_token}` },
      body: "content",
    });
    expect(response.status).toBe(200);
    // sent[2] is the second attempt, after the refused one and the renewal.
    expect(sent[2]?.body).toBe("content");
  });

  // The server replaces the refresh token each time, so separate renewals would compete.
  it("shares one renewal with other requests and tabs", async () => {
    const old = issue();
    save(old);
    const first = await openTab({ fresh: false });
    const second = await openTab({ fresh: false });
    expireToken();

    // Two tabs send five requests at the same time, all with the expired token.
    const token = old.tokens.access_token;
    const responses = await Promise.all(
      [first, first, first, second, second].map((tab) => request(tab, token)),
    );
    expect(responses.map((r) => r.status)).toEqual([200, 200, 200, 200, 200]);
    expect(count(RENEW)).toBe(1);
    expect(second.getSession()).toEqual(first.getSession());

    // A page can still hold the old token for a moment. The tab already has a new one, so the
    // request is repeated without another renewal.
    expect((await request(first, token)).status).toBe(200);
    expect(count(RENEW)).toBe(1);
  });

  it("is not repeated if the renewal fails", async () => {
    const old = issue();
    save(old);
    const tab = await openTab({ fresh: false });
    expireToken();
    handlers[RENEW] = () => problem(401);

    // The caller gets the first 401, and the user is signed out.
    expect((await request(tab, old.tokens.access_token)).status).toBe(401);
    expect(count(DATA)).toBe(1);
    expect(tab.getSession()).toBeNull();
  });

  // A 401 can have other reasons, such as an email that isn't verified. New tokens don't help.
  it("doesn't renew if the token has not expired", async () => {
    const session = issue();
    save(session);
    const tab = await openTab({ fresh: false });
    handlers[DATA] = () => problem(401);

    expect((await request(tab, session.tokens.access_token)).status).toBe(401);
    expect(sent).toHaveLength(1);
  });

  // The request was made as user-1, but user-2 has signed in since. Repeating it with the new
  // tokens would do user-1's action in user-2's account.
  it("is never repeated as another account", async () => {
    const old = issue("user-1");
    save(old);
    const tab = await openTab({ fresh: false });
    expireToken();
    tab.setSession(issue("user-2"));

    expect((await request(tab, old.tokens.access_token)).status).toBe(401);
    expect(sent).toHaveLength(1);
  });
});

// Tabs share local storage, so one tab can change the session while another uses it.
describe("a change in another tab", () => {
  it("is used when it is a renewal", async () => {
    save(issue());
    const tab = await openTab();

    // Another tab saves new tokens. The browser then sends this event to the other tabs.
    const renewed = issue();
    save(renewed);
    window.dispatchEvent(new StorageEvent("storage", { key: "currentUser" }));
    expect(tab.getSession()).toEqual(renewed);
  });

  // This tab still has the old session. Its renewal must not undo what the user did elsewhere.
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

  // The renewal was sent before the user signed out, and its answer arrives afterwards.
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

// Changing the password ends every session, and the answer contains the tokens of a new one.
// The device that changed it must stay signed in, in all of its tabs.
describe("changing the password", () => {
  /** Changes the password the way the settings page does. */
  async function changePassword(tab: Session) {
    // After openTab, so that api.ts uses the session module of the last opened tab.
    const { resetPassword } = await import("../api");
    return tab.replaceSession((token, signal) =>
      resetPassword(token, "old password", "new password", signal),
    );
  }

  /** Makes the server end the old sessions: it renews only the token it returns here. */
  function endOldSessions() {
    let valid: string | undefined;
    handlers[PASSWORD] = () => {
      const session = issue();
      valid = session.tokens.refresh_token;
      return json(200, session);
    };
    handlers[RENEW] = async (r) =>
      !valid || (await r.json()).refresh_token === valid
        ? json(200, issue())
        : problem(401);
  }

  it("continues with the new tokens in every tab", async () => {
    save(issue());
    const other = await openTab();
    const tab = await openTab();
    endOldSessions();

    // Both tabs want to renew when the server has ended the old sessions, but its answer has
    // not arrived yet.
    const renewals: Promise<unknown>[] = [];
    const answer = handlers[PASSWORD]!;
    handlers[PASSWORD] = async (r) => {
      const response = await answer(r);
      renewals.push(tab.renewSession(), other.renewSession());
      return response;
    };
    await changePassword(tab);
    await Promise.all(renewals);

    // Nobody was signed out, and the tabs share one session.
    expect(tab.getSession()).not.toBeNull();
    expect(tab.getSession()).toEqual(saved());
    expect(other.getSession()).toEqual(saved());
  });

  // A tab that was asleep has an expired token, so it must renew before it asks.
  it("renews an expired token first", async () => {
    save(issue());
    const tab = await openTab({ fresh: false });
    endOldSessions();
    expireToken();

    await changePassword(tab);

    expect(sent.map((r) => r.path)).toEqual([RENEW, PASSWORD]);
    // refresh-2 came from the renewal, and refresh-3 from the password change.
    expect(saved()?.tokens.refresh_token).toBe("refresh-3");
    expect(tab.getSession()).toEqual(saved());
  });

  it.each<[string, Handler]>([
    ["a 400", () => problem(400)],
    ["a 502 without a body", () => new Response(null, { status: 502, headers: { "Content-Length": "0" } })],
    // By the server's clock the token has expired, but this tab's clock is behind. Renewing
    // here would wait for the lock that the password change holds, and never finish.
    ["a 401 for an expired token", () =>
      new Response(JSON.stringify({ status: 401, detail: "refused" }), {
        status: 401,
        headers: { Date: new Date(START.getTime() + 3_600_000).toUTCString() },
      })],
  ])("keeps the session after %s", async (_, refuse) => {
    const session = issue();
    save(session);
    const tab = await openTab();
    handlers[PASSWORD] = refuse;

    await expect(changePassword(tab)).rejects.toThrow();
    expect(tab.getSession()).toEqual(session);
    expect(saved()).toEqual(session);

    // The lock is free again, so the tab can still renew.
    await tab.renewSession();
    expect(saved()?.tokens.refresh_token).toBe("refresh-2");
  });

  // The answer arrives after the user signed out. It must not sign them in again.
  it("doesn't undo signing out", async () => {
    save(issue());
    const tab = await openTab();
    handlers[PASSWORD] = () => {
      tab.setSession(null);
      return json(200, issue());
    };

    await changePassword(tab);
    expect(tab.getSession()).toBeNull();
    expect(saved()).toBeNull();
  });
});
