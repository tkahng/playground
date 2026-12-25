import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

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

it("shows exact prices and names the popular package once", async () => {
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
  render(<PointsSettingsPage />);

  expect(await screen.findByText("$4.99")).toBeInTheDocument();
  expect(screen.getByText("$10.00")).toBeInTheDocument();
  expect(screen.getByText("$19.50")).toBeInTheDocument();
  expect(screen.getAllByText(/popular/i)).toHaveLength(1);
});
