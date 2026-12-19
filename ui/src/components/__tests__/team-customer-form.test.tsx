import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";
import { SubscriptionWithPrice, TeamMember } from "@/schema.types";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

vi.mock("@/lib/api", () => ({
  createTeamBillingPortalSession: vi.fn(),
  createTeamCheckoutSession: vi.fn(),
  getProductsWithPrices: vi.fn(),
}));

import { useTeam } from "@/hooks/use-team";
import {
  createTeamBillingPortalSession,
  createTeamCheckoutSession,
  getProductsWithPrices,
} from "@/lib/api";
import { toast } from "sonner";
import TeamCustomerForm from "../team-customer-form";

const price = {
  id: "price_1",
  currency: "usd",
  interval: "month",
  unit_amount: 5000,
};

const subscription = {
  quantity: 1,
  status: "active",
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

  const withStatus = (status: string) =>
    ({ ...subscription, status }) as SubscriptionWithPrice;

  it.each([
    ["past_due", /You keep the Pro plan for now/],
    ["unpaid", /The Pro plan is off until the open invoice is paid/],
  ])("says that the last payment failed when %s", async (status, detail) => {
    mockMember("owner", true);
    const { unmount } = render(
      <TeamCustomerForm subscription={withStatus(status)} />,
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The last payment failed",
    );
    expect(screen.getByRole("alert")).toHaveTextContent(detail);
    expect(
      screen.getByRole("button", { name: "Open customer portal" }),
    ).toBeEnabled();
    unmount();

    mockMember("member", false);
    render(<TeamCustomerForm subscription={withStatus(status)} />);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Ask the billing owner",
    );
    expect(
      screen.queryByRole("button", { name: "Open customer portal" }),
    ).not.toBeInTheDocument();
  });

  it.each(["unpaid", "paused"])(
    "does not say the team is on the plan when %s",
    async (status) => {
      mockMember("owner", true);
      render(<TeamCustomerForm subscription={withStatus(status)} />);
      expect(
        await screen.findByRole("button", { name: "Open customer portal" }),
      ).toBeEnabled();
      expect(
        screen.getByText(`Your Pro subscription is ${status}.`),
      ).toBeInTheDocument();
      expect(screen.queryByText(/currently on the Pro/)).not.toBeInTheDocument();
    },
  );

  it("shows no payment warning for an active subscription", async () => {
    mockMember("owner", true);
    render(<TeamCustomerForm subscription={subscription} />);
    expect(await screen.findByText(/on the Pro plan/)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows why checkout was refused", async () => {
    mockMember("owner", true);
    vi.mocked(createTeamCheckoutSession).mockRejectedValue(
      new Error("There is already a subscription."),
    );
    render(<TeamCustomerForm subscription={null} />);
    fireEvent.click(await screen.findByRole("button", { name: "Subscribe" }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "There is already a subscription.",
      ),
    );
    expect(screen.getByRole("button", { name: "Subscribe" })).toBeEnabled();
  });

  it("shows why the customer portal didn't open", async () => {
    mockMember("owner", true);
    vi.mocked(createTeamBillingPortalSession).mockRejectedValue(
      new Error("Stripe is unavailable."),
    );
    render(<TeamCustomerForm subscription={subscription} />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Open customer portal" }),
    );
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Stripe is unavailable."),
    );
    expect(createTeamBillingPortalSession).toHaveBeenCalledWith(
      "test-access-token",
      "team-1",
    );
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Open customer portal" }),
      ).toBeEnabled(),
    );
  });
});
