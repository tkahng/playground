import { AuthContext } from "@/context/auth-context";
import { mockAuthContext, mockUserTokens, render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/lib/api", () => ({
  createPointsCheckoutSession: vi.fn(),
  getProductsWithPrices: vi.fn(),
}));
vi.mock("@/lib/rps-game-queries", () => ({
  rpsGameQueries: {
    getLedgerBalance: vi.fn().mockResolvedValue({ available_balance: 10 }),
  },
}));

import { getProductsWithPrices } from "@/lib/api";
import PointsSettingsPage from "../points-settings";

beforeEach(() => {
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

// The page as someone sees it whose email is verified, or not when the date is null.
function renderPage(email_verified_at: string | null) {
  const user = { ...mockUserTokens.user, email_verified_at };
  render(
    <AuthContext.Provider
      value={{ ...mockAuthContext, user: { ...mockUserTokens, user } }}
    >
      <PointsSettingsPage />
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
