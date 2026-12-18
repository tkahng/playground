import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/lib/api", () => ({
  adminStripeProducts: vi.fn(),
  adminStripeSyncProductsAndPrices: vi.fn(),
}));

vi.mock("@/hooks/use-search-params", () => {
  const result = [new URLSearchParams(), vi.fn()];
  return { useSearchParams: () => result };
});

import { adminStripeProducts } from "@/lib/api";
import ProductsListPage from "../products-list";

const product = {
  active: true,
  name: "Pro",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

describe("ProductsListPage", () => {
  beforeEach(() => {
    vi.mocked(adminStripeProducts).mockResolvedValue({
      data: [
        { ...product, id: "prod_ok" },
        { ...product, id: "prod_bad", warnings: ["the product has no type"] },
      ],
      meta: { total: 2 },
    } as unknown as Awaited<ReturnType<typeof adminStripeProducts>>);
  });

  it("shows what is wrong with a mislabelled product", async () => {
    render(<ProductsListPage />);
    const bad = (await screen.findByText("prod_bad")).closest("tr");
    const ok = screen.getByText("prod_ok").closest("tr");
    expect(bad).toHaveTextContent("the product has no type");
    expect(ok).not.toHaveTextContent("the product has no type");
  });

  it("says that a sync deactivates what no longer exists in Stripe", async () => {
    render(<ProductsListPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Sync Stripe Data" }),
    );
    expect(
      screen.getByText(/no longer exist in Stripe are deactivated/),
    ).toBeInTheDocument();
  });
});
