import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));
vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/lib/team-queries", () => ({
  deleteMember: vi.fn(),
  getTeamTeamMembers: vi.fn(),
  inviteTeamMember: vi.fn(),
  reassignBillingAccess: vi.fn(),
  updateTeamMember: vi.fn(),
}));

import { useTeam } from "@/hooks/use-team";
import { getTeamTeamMembers } from "@/lib/team-queries";
import TeamMembersSettingPage from "../settings/team-members-settings";

describe("TeamMembersSettingPage", () => {
  beforeEach(() => {
    vi.mocked(getTeamTeamMembers).mockResolvedValue({
      data: [
        {
          id: "member-2",
          role: "member",
          has_billing_access: false,
          user: { name: "Ada", email: "ada@example.com" },
        },
      ],
      meta: { total: 1 },
    } as never);
  });

  it.each([
    { role: "owner", canManage: true },
    { role: "member", canManage: false },
    { role: "guest", canManage: false },
    { role: null, canManage: false },
  ] as const)(
    "shows $role the members and only the actions they can use",
    async ({ role, canManage }) => {
      const teamMember = role && { id: "member-1", team_id: "team-1", role };
      vi.mocked(useTeam).mockReturnValue({
        team: { id: "team-1", name: "Acme", slug: "acme", member: teamMember },
        teamMember,
        setTeam: vi.fn(),
      } as unknown as ReturnType<typeof useTeam>);
      render(<TeamMembersSettingPage />);

      expect(await screen.findByText("ada@example.com")).toBeInTheDocument();
      expect(
        screen.queryAllByRole("button", { name: "Invite Member" }),
      ).toHaveLength(canManage ? 1 : 0);
      expect(
        screen.queryAllByRole("button", { name: "Open menu" }),
      ).toHaveLength(canManage ? 1 : 0);
      expect(screen.queryAllByText(/invite team members/i)).toHaveLength(
        canManage ? 1 : 0,
      );
    },
  );
});
