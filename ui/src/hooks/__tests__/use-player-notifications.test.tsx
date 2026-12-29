import { AuthContext } from "@/context/auth-context";
import { PlayerContext } from "@/context/player-context";
import { usePlayerNotifications } from "@/hooks/use-player-notifications";
import { friendsQueries } from "@/lib/friends-queries";
import { Player } from "@/schema.types";
import {
  createTestQueryClient,
  mockAuthContext,
  mockUserTokens,
} from "@/test/test-utils";
import { QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, cleanup, render } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

/** Stands in for the browser's EventSource. The test decides what happens to the connection. */
class FakeEventSource extends EventTarget {
  static readonly CLOSED = 2;
  readyState = 0;
  constructor(readonly url: string) {
    super();
    streams.push(this);
  }
  close() {
    this.readyState = 2;
  }
  opens() {
    this.readyState = 1;
    act(() => void this.dispatchEvent(new Event("open")));
  }
  /** The connection was lost, and the browser connects again by itself. */
  drops() {
    this.readyState = 0;
    act(() => void this.dispatchEvent(new Event("error")));
  }
  /** The server refused the connection. The browser gives up for good. */
  isRefused() {
    this.readyState = 2;
    act(() => void this.dispatchEvent(new Event("error")));
  }
  receives(event: string) {
    act(() => void this.dispatchEvent(new MessageEvent(event)));
  }
}

let streams: FakeEventSource[];
/** How often the page loaded each kind of data. */
let loads: Record<string, number>;

function Page() {
  usePlayerNotifications();
  const load = (key: string) => () => (loads[key] = (loads[key] ?? 0) + 1);
  useQuery({ queryKey: [{ key: "rps-games", page: 0 }], queryFn: load("games") });
  useQuery({ queryKey: [{ key: "find-rps-game", id: "game-1" }], queryFn: load("game") });
  useQuery({ queryKey: [{ key: "ledger-balance" }], queryFn: load("balance") });
  useQuery({ queryKey: [{ key: "friend-requests" }], queryFn: load("requests") });
  return null;
}

const settle = (ms = 1) => act(() => vi.advanceTimersByTimeAsync(ms));

/** Opens a page of a signed-in player. In strict mode, as the app runs in development. */
async function openPage() {
  const queryClient = createTestQueryClient();
  const page = (access_token: string) => (
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <AuthContext.Provider
          value={{
            ...mockAuthContext,
            user: {
              ...mockUserTokens,
              tokens: { ...mockUserTokens.tokens, access_token },
            },
          }}
        >
          <PlayerContext.Provider
            value={{ player: { id: "player-1" } as Player, setPlayer: () => {} }}
          >
            <Page />
          </PlayerContext.Provider>
        </AuthContext.Provider>
      </QueryClientProvider>
    </StrictMode>
  );
  const view = render(page("token-1"));
  await settle();
  return {
    async renewSession() {
      view.rerender(page("token-2"));
      await settle();
    },
    close: view.unmount,
  };
}

const openStreams = () => streams.filter((s) => s.readyState !== 2);
const current = () => openStreams()[0]!;
const everything = { games: 1, game: 1, balance: 1, requests: 1 };

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("EventSource", FakeEventSource);
  streams = [];
  loads = {};
  // Each ticket is different, as on the server.
  let tickets = 0;
  vi.spyOn(friendsQueries, "issuePlayerSseTicket").mockImplementation(
    async () => ({ ticket: `ticket-${++tickets}` }),
  );
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// The server closes a connection that can't keep up, and every connection when it restarts. The
// page must connect again and load what it missed, or it shows old data until a reload.
describe("losing the live connection", () => {
  it("loads what it missed when the browser connects again", async () => {
    await openPage();
    current().opens();
    await settle();

    // The server closes the stream, and the ticket is still valid.
    const stream = current();
    stream.drops();
    loads = {};
    stream.opens();
    await settle();

    expect(loads).toEqual(everything);
  });

  it("asks for a new ticket when the old one is refused", async () => {
    await openPage();
    const old = current();
    old.opens();
    await settle();

    // A ticket is valid for a minute, so a later attempt to connect is refused.
    old.isRefused();
    await settle(10_000);
    expect(openStreams()).toHaveLength(1);
    expect(current().url).not.toBe(old.url);

    // The new connection loads what was missed, and later events reach the page.
    loads = {};
    current().opens();
    await settle();
    expect(loads).toEqual(everything);
    current().receives("friend_request");
    await settle();
    expect(loads).toEqual({ ...everything, requests: 2 });
  });

  it("tries again when it can't get a ticket", async () => {
    vi.mocked(friendsQueries.issuePlayerSseTicket).mockRejectedValue(
      new Error("offline"),
    );
    await openPage();
    expect(streams).toHaveLength(0);

    vi.mocked(friendsQueries.issuePlayerSseTicket).mockResolvedValue({
      ticket: "later",
    });
    await settle(10_000);
    expect(openStreams()).toHaveLength(1);
  });

  it("listens on the new connection after the session is renewed", async () => {
    const page = await openPage();
    current().opens();
    await page.renewSession();
    expect(openStreams()).toHaveLength(1);
    current().opens();
    await settle();

    loads = {};
    current().receives("friend_request");
    await settle();
    expect(loads).toEqual({ requests: 1 });
  });

  it("stops when the page closes", async () => {
    // The page closes while it waits to connect again.
    const page = await openPage();
    current().isRefused();
    page.close();

    const tickets = vi.mocked(friendsQueries.issuePlayerSseTicket).mock.calls;
    const before = tickets.length;
    await settle(60_000);
    expect(tickets).toHaveLength(before);
    expect(openStreams()).toHaveLength(0);
  });
});

// An open page must show what the server changed, including points that were returned.
describe("game events", () => {
  it.each([
    // A game that ends returns or pays out points.
    ["rps_game_expired", { games: 1, game: 1, balance: 1 }],
    ["rps_game_cancelled", { games: 1, game: 1, balance: 1 }],
    ["rps_game_completed", { games: 1, game: 1, balance: 1 }],
    // A rematch has no bet.
    ["rps_rematch_expired", { games: 1, game: 1 }],
  ])("%s refreshes what it changed", async (event, expected) => {
    await openPage();
    current().opens();
    await settle();

    loads = {};
    current().receives(event);
    await settle();
    expect(loads).toEqual(expected);
  });
});
