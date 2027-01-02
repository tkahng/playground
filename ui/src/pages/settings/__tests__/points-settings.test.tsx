import { AuthContext } from "@/context/auth-context";
import { PlayerProvider } from "@/context/player-context";
import { friendsQueries } from "@/lib/friends-queries";
import { mockAuthContext, mockUserTokens, render } from "@/test/test-utils";
import { act, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/lib/api", () => ({
  createPointsCheckoutSession: vi.fn(),
  getProductsWithPrices: vi.fn(),
}));
vi.mock("@/lib/rps-game-queries", () => ({
  rpsGameQueries: {
    getLedgerBalance: vi.fn(),
    getUserPlayer: vi.fn(),
  },
}));

import { getProductsWithPrices } from "@/lib/api";
import { rpsGameQueries } from "@/lib/rps-game-queries";
import PointsSettingsPage from "../points-settings";

/** Every live connection the page opened. The test sends the server's messages. */
let streams: EventTarget[];

beforeEach(() => {
  // A user with 10 points who has never played. Their live connections are fake.
  streams = [];
  vi.stubGlobal(
    "EventSource",
    class extends EventTarget {
      constructor() {
        super();
        streams.push(this);
      }
      close() {}
    },
  );
  vi.spyOn(friendsQueries, "issuePlayerSseTicket").mockResolvedValue({
    ticket: "ticket-1",
  });
  hasBalance(10);
  vi.mocked(rpsGameQueries.getUserPlayer).mockResolvedValue({
    data: null,
  } as never);

  // Three packages for sale.
  const price = (id: string, unit_amount: number) => ({
    id,
    unit_amount,
    currency: "usd",
    metadata: { points_amount: "100" },
  });
  vi.mocked(getProductsWithPrices).mockResolvedValue({
    data: [
      {
        metadata: { type: "points" },
        prices: [price("a", 499), price("b", 1000), price("c", 1950)],
      },
    ],
  } as never);
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
});

/** From now on, the server answers with this balance. */
function hasBalance(available_balance: number) {
  vi.mocked(rpsGameQueries.getLedgerBalance).mockResolvedValue({
    available_balance,
  } as never);
}

// The page as someone sees it whose email is verified, or not when the date is null.
function renderPage(email_verified_at: string | null) {
  const user = { ...mockUserTokens.user, email_verified_at };
  render(
    <AuthContext.Provider
      value={{ ...mockAuthContext, user: { ...mockUserTokens, user } }}
    >
      <PlayerProvider>
        <PointsSettingsPage />
      </PlayerProvider>
    </AuthContext.Provider>,
  );
}

it("shows exact prices and names the popular package once", async () => {
  renderPage("2024-01-01T00:00:00Z");

  expect(await screen.findByText("$4.99")).toBeInTheDocument();
  expect(screen.getByText("$10.00")).toBeInTheDocument();
  expect(screen.getByText("$19.50")).toBeInTheDocument();
  expect(screen.getAllByText(/popular/i)).toHaveLength(1);
});

// The server refuses a checkout without a verified email, so the page says what to do first.
it("asks an unverified user to verify their email before buying", async () => {
  renderPage(null);

  const link = await screen.findByRole("link", { name: /verify your email/i });
  expect(link).toHaveAttribute("href", "/account/settings");
  for (const button of screen.getAllByRole("button", { name: "Buy" })) {
    expect(button).toBeDisabled();
  }
});

it("lets a verified user buy", async () => {
  renderPage("2024-01-01T00:00:00Z");

  for (const button of await screen.findAllByRole("button", { name: "Buy" })) {
    expect(button).toBeEnabled();
  }
  expect(screen.queryByText(/verify your email/i)).not.toBeInTheDocument();
});

// Bets end while the page is open, and the player must see the points they have now. This must also
// work right after signing in, when no page has loaded the player yet.
it("shows the new balance when a bet is paid out or given back", async () => {
  // A player with 10 points. The page opens one connection for them.
  vi.mocked(rpsGameQueries.getUserPlayer).mockResolvedValue({
    data: { id: "player-1", user_id: mockUserTokens.user.id },
  } as never);
  renderPage("2024-01-01T00:00:00Z");
  expect(await screen.findByText(/10 pts$/)).toBeInTheDocument();
  await waitFor(() => expect(streams).toHaveLength(1));

  // They win a bet.
  hasBalance(30);
  act(() => void streams[0]!.dispatchEvent(new MessageEvent("rps_game_completed")));
  expect(await screen.findByText(/30 pts$/)).toBeInTheDocument();

  // Another game expires, so they get their bet back.
  hasBalance(35);
  act(() => void streams[0]!.dispatchEvent(new MessageEvent("rps_game_expired")));
  expect(await screen.findByText(/35 pts$/)).toBeInTheDocument();
  expect(streams).toHaveLength(1);
});

// Someone who has never played has no player to connect for, but can still buy points.
it("works without a player", async () => {
  renderPage("2024-01-01T00:00:00Z");

  expect(await screen.findByText(/10 pts$/)).toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: "Buy" })).toHaveLength(3);
  await waitFor(() => expect(rpsGameQueries.getUserPlayer).toHaveBeenCalled());
  expect(friendsQueries.issuePlayerSseTicket).not.toHaveBeenCalled();
});
