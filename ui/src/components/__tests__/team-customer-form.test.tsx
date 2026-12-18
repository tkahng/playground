import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";
import { SubscriptionWithPrice, TeamMember } from "@/schema.types";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("@/lib/api", () => ({
  createTeamBillingPortalSession: vi.fn(),
  createTeamCheckoutSession: vi.fn(),
  getProductsWithPrices: vi.fn(),
}));

import { useTeam } from "@/hooks/use-team";
import { getProductsWithPrices } from "@/lib/api";
import TeamCustomerForm from "../team-customer-form";

const price = {
  id: "price_1",
  currency: "usd",
  interval: "month",
  unit_amount: 5000,
};

const subscription = {
  quantity: 1,
  price: { ...price, product: { name: "Pro" } },
} as unknown as SubscriptionWithPrice;

function mockMember(role: TeamMember["role"], has_billing_access: boolean) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: { role, has_billing_access },
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

describe("TeamCustomerForm", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getProductsWithPrices).mockResolvedValue({
      data: [{ id: "prod_1", name: "Pro", prices: [price] }],
    } as unknown as Awaited<ReturnType<typeof getProductsWithPrices>>);
  });

  it("shows the billing buttons to an owner with billing access", async () => {
    mockMember("owner", true);
    const { unmount } = render(<TeamCustomerForm subscription={null} />);
    expect(
      await screen.findByRole("button", { name: "Subscribe" }),
    ).toBeEnabled();
    unmount();

    render(<TeamCustomerForm subscription={subscription} />);
    expect(
      await screen.findByRole("button", { name: "Open customer portal" }),
    ).toBeEnabled();
  });

  it("requests only subscription products", async () => {
    mockMember("owner", true);
    render(<TeamCustomerForm subscription={null} />);
    expect(await screen.findByText("Pro")).toBeInTheDocument();
    expect(getProductsWithPrices).toHaveBeenCalledWith(
      undefined,
      "subscription",
    );
  });

  it.each([
    ["plain member", "member", false],
    ["member with billing access", "member", true],
    ["owner without billing access", "owner", false],
  ] as const)("hides the billing buttons from a %s", async (_, role, access) => {
    mockMember(role, access);
    const { unmount } = render(<TeamCustomerForm subscription={null} />);
    expect(await screen.findByText("Pro")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Subscribe" }),
    ).not.toBeInTheDocument();
    unmount();

    render(<TeamCustomerForm subscription={subscription} />);
    expect(await screen.findByText(/on the Pro plan/)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Open customer portal" }),
    ).not.toBeInTheDocument();
  });
});
