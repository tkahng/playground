import { refreshToken, signOut } from "@/lib/api";
import { ApiError } from "@/lib/error";
import { UserInfoTokens } from "@/schema.types";
import { jwtDecode } from "jwt-decode";

// The saved sign-in, and everything that renews it. It is kept outside React because
// requests need it too. All tabs share the copy in local storage.

const STORAGE_KEY = "currentUser";
/** What the team and player contexts save. It belongs to one account. */
const ACCOUNT_KEYS = ["currentTeamWithMember", "currentTeamMember", "currentPlayer"];
/** Renew this long before the access token expires. */
const RENEW_BEFORE_MS = 60_000;
/** The shortest time between two renewals, also after a failed one. */
const RETRY_MS = 30_000;
const RENEWAL_TIMEOUT_MS = 15_000;
/** The longest time setTimeout accepts. */
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

let current: UserInfoTokens | null = null;
let renewAt = 0;
let renewal: Promise<UserInfoTokens> | null = null;
/** Set once this tab reloads because another tab changed the account. */
let leaving = false;
const listeners = new Set<() => void>();

function readSaved(): UserInfoTokens | null {
  try {
    return JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "null");
  } catch (err) {
    console.error(err);
    return null;
  }
}

function save(session: UserInfoTokens | null) {
  try {
    // Before saving, so that this never removes what the next account saves.
    if (readSaved()?.user.id !== session?.user.id) {
      ACCOUNT_KEYS.forEach((key) => window.localStorage.removeItem(key));
    }
    if (session) {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(session));
    } else {
      window.localStorage.removeItem(STORAGE_KEY);
    }
  } catch (err) {
    console.error(err);
  }
}

function expiresAt(accessToken: string): number | undefined {
  try {
    const { exp } = jwtDecode(accessToken);
    return exp === undefined ? undefined : exp * 1000;
  } catch {
    return undefined;
  }
}

function setCurrent(session: UserInfoTokens | null, nextRenewal: number) {
  current = session;
  renewAt = nextRenewal;
  listeners.forEach((listener) => listener());
}

/** Uses tokens that were just issued. Counts from now, in case this clock is wrong. */
function adopt(session: UserInfoTokens) {
  const lifetime = session.tokens.expires_in * 1000;
  setCurrent(
    session,
    Date.now() + Math.max(lifetime - RENEW_BEFORE_MS, lifetime / 2, RETRY_MS),
  );
}

const isSameSignIn = (a: UserInfoTokens | null, b: UserInfoTokens | null) =>
  a?.tokens.refresh_token === b?.tokens.refresh_token;

export function loadSession(): UserInfoTokens | null {
  const saved = readSaved();
  const expiry = saved ? expiresAt(saved.tokens.access_token) : undefined;
  setCurrent(saved, expiry ? expiry - RENEW_BEFORE_MS : 0);
  return saved;
}

export const getSession = () => current;

/**
 * Whether another tab signed out or signed in as someone else. If so, this tab reloads, which
 * drops everything it holds of the old account. It leaves local storage alone, because that
 * belongs to the new account now.
 */
function leaveOldAccount(): boolean {
  if (leaving) return true;
  if (!current) return false;
  try {
    // Without local storage, tabs can't share a sign-in.
    window.localStorage.getItem(STORAGE_KEY);
  } catch {
    return false;
  }
  if (readSaved()?.user.id === current.user.id) return false;
  leaving = true;
  window.location.reload();
  return true;
}

/** Stops a request that would still be sent as the old account. */
function assertSameAccount() {
  if (leaveOldAccount()) throw new Error("You signed out or switched accounts in another tab");
}

/** Signs in, or signs out with null. */
export function setSession(session: UserInfoTokens | null) {
  save(session);
  if (session) adopt(session);
  else setCurrent(null, 0);
}

export function subscribeToSession(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

async function renew(before: UserInfoTokens): Promise<UserInfoTokens> {
  // Another tab may have renewed it while this one waited.
  const saved = readSaved();
  if (saved?.user.id === before.user.id && !isSameSignIn(saved, before)) {
    if (isSameSignIn(current, before)) adopt(saved);
    return saved;
  }
  // Another tab may have signed out, or signed in as someone else. Leave its copy alone.
  const replaceSaved = (session: UserInfoTokens | null) => {
    if (isSameSignIn(readSaved(), before)) save(session);
  };
  try {
    const renewed = await refreshToken(
      { refresh_token: before.tokens.refresh_token },
      AbortSignal.timeout(RENEWAL_TIMEOUT_MS),
    );
    // A failed request without a body looks like this.
    if (!renewed) throw new Error("The renewal returned nothing");
    if (!isSameSignIn(current, before)) {
      throw new Error("The sign-in changed during the renewal");
    }
    replaceSaved(renewed);
    adopt(renewed);
    return renewed;
  } catch (error) {
    if (isSameSignIn(current, before)) {
      // Only a 401 means that the session is over. Try again later after anything else.
      if (ApiError.isApiError(error) && error.status === 401) {
        replaceSaved(null);
        setCurrent(null, 0);
      } else {
        setCurrent(current, Date.now() + RETRY_MS);
      }
    }
    throw error;
  }
}

/** Runs one task at a time, also between tabs, because each task replaces the refresh token. */
const withRenewalLock = <T>(task: () => Promise<T>): Promise<T> =>
  navigator.locks ? navigator.locks.request("renew-session", task) : task();

/**
 * Gets new tokens. Calls at the same time share one renewal, also between tabs, because the
 * server replaces the refresh token each time.
 */
export function renewSession(): Promise<UserInfoTokens> {
  const before = current;
  if (!before) return Promise.reject(new Error("Not signed in"));
  renewal ??= withRenewalLock(() => renew(before)).finally(() => {
    renewal = null;
  });
  return renewal;
}

/**
 * Sends a request that ends all sessions and returns the tokens of a new one, and uses those.
 * No tab renews meanwhile, because its refresh token would be refused and sign the user out.
 * The request can't use fetchWithSession: a renewal inside it would wait for this lock forever.
 */
export function replaceSession(
  send: (accessToken: string, signal: AbortSignal) => Promise<UserInfoTokens>,
): Promise<void> {
  return withRenewalLock(async () => {
    if (!current) throw new Error("Not signed in");
    assertSameAccount();
    const before = renewAt > Date.now() ? current : await renew(current);
    const session = await send(
      before.tokens.access_token,
      AbortSignal.timeout(RENEWAL_TIMEOUT_MS),
    );
    // A failed request without a body looks like this.
    if (!session) throw new Error("The request returned nothing");
    // The user may have signed out, or signed in as someone else, in this tab or another.
    if (readSaved()?.user.id === before.user.id) save(session);
    if (current?.user.id === before.user.id) adopt(session);
  });
}

/**
 * Signs out in the browser, and then ends the session on the server. Waits for a renewal that is
 * running, also in another tab, because that one still gets a new refresh token.
 */
export async function endSession(): Promise<void> {
  const ended = await withRenewalLock(async () => {
    // Another tab may have renewed the session, and this tab not heard of it yet.
    const saved = readSaved();
    const latest = saved?.user.id === current?.user.id ? saved : current;
    setSession(null);
    return latest;
  });
  if (!ended) return;
  // Nobody waits for this. If it fails, the browser is still signed out.
  signOut(ended.tokens.refresh_token).catch(console.error);
}

/** Renews the session before it expires, and when a sleeping tab wakes up. */
export function keepSessionFresh() {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const check = () => {
    clearTimeout(timer);
    if (!current) return;
    const wait = renewAt - Date.now();
    if (wait <= 0) {
      renewSession().catch(() => {});
    } else {
      timer = setTimeout(check, Math.min(wait, MAX_TIMEOUT_MS));
    }
  };
  // Another tab changed the saved sign-in. The key is null when it cleared local storage.
  const onStorage = (event: StorageEvent) => {
    if (event.key !== STORAGE_KEY && event.key !== null) return;
    if (leaveOldAccount()) return;
    // It renewed this session, or signed in while this tab was signed out.
    const saved = readSaved();
    if (saved && !isSameSignIn(saved, current)) adopt(saved);
  };
  const unsubscribe = subscribeToSession(check);
  window.addEventListener("storage", onStorage);
  document.addEventListener("visibilitychange", check);
  check();
  return () => {
    clearTimeout(timer);
    unsubscribe();
    window.removeEventListener("storage", onStorage);
    document.removeEventListener("visibilitychange", check);
  };
}

/** A session to repeat a refused request with, or null if renewing wouldn't help. */
async function sessionForRetry(refused: string, serverTime: number) {
  const hasExpired = (token: string) => {
    const expiry = expiresAt(token);
    return expiry !== undefined && expiry <= serverTime;
  };
  // A 401 can have other reasons, such as an email that isn't verified.
  if (!current || !hasExpired(refused) || leaveOldAccount()) return null;
  // Never repeat one account's request as another.
  if (jwtDecode<{ user_id?: string }>(refused).user_id !== current.user.id) return null;
  if (!hasExpired(current.tokens.access_token)) return current;
  return renewSession().catch(() => null);
}

/** fetch, but a request refused for an expired access token is repeated once with a new one. */
export async function fetchWithSession(
  input: string | Request,
  init?: RequestInit,
): Promise<Response> {
  assertSameAccount();
  const isRequest = input instanceof Request;
  const headers = new Headers(init?.headers ?? (isRequest ? input.headers : {}));
  // The body of a Request can be read only once.
  const again = isRequest ? input.clone() : input;
  const response = await fetch(input, init);
  const refused = headers.get("Authorization")?.replace(/^Bearer /i, "");
  if (response.status !== 401 || !refused) return response;

  const serverTime = Date.parse(response.headers.get("Date") ?? "") || Date.now();
  const session = await sessionForRetry(refused, serverTime);
  if (!session) return response;
  headers.set("Authorization", `Bearer ${session.tokens.access_token}`);
  return fetch(again, { ...init, headers });
}
