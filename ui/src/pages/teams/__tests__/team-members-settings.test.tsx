import { render } from "@/test/test-utils";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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
import {
  deleteMember,
  getTeamTeamMembers,
  reassignBillingAccess,
  updateTeamMember,
} from "@/lib/team-queries";
import TeamMembersSettingPage from "../settings/team-members-settings";

function mockMembers(...members: object[]) {
  vi.mocked(getTeamTeamMembers).mockResolvedValue({
    data: members,
    meta: { total: members.length },
  } as never);
}

const ada = {
  id: "member-2",
  role: "owner",
  has_billing_access: false,
  user: { name: "Ada", email: "ada@example.com" },
};

describe("TeamMembersSettingPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockMembers(ada);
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

  describe("shows the change after", () => {
    async function openMenuItem(name: string) {
      const teamMember = {
        id: "member-1",
        team_id: "team-1",
        role: "owner",
        has_billing_access: true,
      };
      vi.mocked(useTeam).mockReturnValue({
        team: { id: "team-1", name: "Acme", slug: "acme", member: teamMember },
        teamMember,
        setTeam: vi.fn(),
      } as unknown as ReturnType<typeof useTeam>);
      const user = userEvent.setup();
      render(<TeamMembersSettingPage />);
      await user.click(await screen.findByRole("button", { name: "Open menu" }));
      await user.click(await screen.findByRole("menuitem", { name }));
      return { user, dialog: within(await screen.findByRole("dialog")) };
    }

    it("a role change", async () => {
      vi.mocked(updateTeamMember).mockImplementation(async () => {
        mockMembers({ ...ada, role: "guest" });
        return undefined as never;
      });
      const { user, dialog } = await openMenuItem("Edit");
      await user.click(dialog.getByRole("button", { name: "Save" }));

      expect(await screen.findByRole("cell", { name: "guest" })).toBeVisible();
    });

    it("a removal", async () => {
      vi.mocked(deleteMember).mockImplementation(async () => {
        mockMembers();
        return undefined as never;
      });
      const { user, dialog } = await openMenuItem("Delete");
      await user.click(dialog.getByRole("button", { name: "Delete" }));

      await waitFor(() =>
        expect(screen.queryByText("ada@example.com")).not.toBeInTheDocument(),
      );
    });

    it("a billing handover", async () => {
      vi.mocked(reassignBillingAccess).mockImplementation(async () => {
        mockMembers({ ...ada, user: { ...ada.user, name: "Ada, billing" } });
        return undefined as never;
      });
      const { user, dialog } = await openMenuItem("Reassign Billing Access");
      await user.click(dialog.getByRole("button", { name: "Reassign" }));

      expect(await screen.findByText("Ada, billing")).toBeInTheDocument();
    });
  });
});
