import { PlayerContext } from "@/context/player-context";
import { friendsQueries } from "@/lib/friends-queries";
import { Route } from "@/routes/_authenticated/account/_accountLayout/rock-paper-scissors";
import { Player } from "@/schema.types";
import { render, waitFor } from "@/test/test-utils";
import { afterEach, expect, it, vi } from "vitest";

// Only the connection matters here, not what the page shows.
vi.mock("@/pages/account/rock-paper-scissors/rock-paper-scissors", () => ({
  default: () => null,
}));
vi.mock("@/layouts/player-layout", () => ({
  default: ({ children }: { children: React.ReactNode }) => children,
}));

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// The games page must be connected to live updates, or players see an expired or finished game only
// after they load the page again.
it("connects the games page to live updates", async () => {
  const urls: string[] = [];
  vi.stubGlobal(
    "EventSource",
    class extends EventTarget {
      constructor(url: string) {
        super();
        urls.push(url);
      }
      close() {}
    },
  );
  vi.spyOn(friendsQueries, "issuePlayerSseTicket").mockResolvedValue({
    ticket: "ticket-1",
  });

  // The router loads the page's code separately, so load it before rendering.
  const Page = Route.options.component!;
  await Page.preload?.();
  render(
    <PlayerContext.Provider
      value={{ player: { id: "player-1" } as Player, setPlayer: () => {} }}
    >
      <Page />
    </PlayerContext.Provider>,
  );

  await waitFor(() =>
    expect(urls).toEqual(["/api/players/player-1/sse?ticket=ticket-1"]),
  );
});
