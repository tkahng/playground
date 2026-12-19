import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));
vi.mock("@/hooks/use-auth-provider", () => ({
  useAuthProvider: () => ({ user: { tokens: { access_token: "token" } } }),
}));
vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/components/team-customer-form", () => ({
  default: ({ subscription }: { subscription: { id: string } | null }) => (
    <div>{subscription ? subscription.id : "no plan"}</div>
  ),
}));
vi.mock("@/lib/api", () => ({ getTeamSubscriptions: vi.fn() }));

import { useTeam } from "@/hooks/use-team";
import { getTeamSubscriptions } from "@/lib/api";
import TeamBillingSettingPage from "../settings/team-billing-settings";

function mockTeam(id: string) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id, name: id, slug: id },
  } as unknown as ReturnType<typeof useTeam>);
}

it("doesn't show the last team's plan after switching teams", async () => {
  vi.mocked(getTeamSubscriptions).mockImplementation((async (
    _token: string,
    teamId: string,
  ) => (teamId === "team-1" ? { id: "sub_team_1" } : null)) as never);
  mockTeam("team-1");
  const { rerender } = render(<TeamBillingSettingPage />);
  expect(await screen.findByText("sub_team_1")).toBeInTheDocument();

  mockTeam("team-2");
  rerender(<TeamBillingSettingPage />);
  expect(screen.queryByText("sub_team_1")).not.toBeInTheDocument();
  expect(await screen.findByText("no plan")).toBeInTheDocument();
});
