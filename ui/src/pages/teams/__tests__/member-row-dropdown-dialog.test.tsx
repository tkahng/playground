import { useQuery } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { toast } from "sonner";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";
import { TeamMember, TeamMemberRole } from "@/schema.types";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("@/lib/team-queries", () => ({
  deleteMember: vi.fn(),
  reassignBillingAccess: vi.fn(),
  updateTeamMember: vi.fn(),
}));

import { useTeam } from "@/hooks/use-team";
import { updateTeamMember } from "@/lib/team-queries";
import { MemberRowDropdownMenuDialog } from "../settings/member-row-dropdown-dialog";

it("drops the current member's billing access after reassigning it", async () => {
  const setTeam = vi.fn();
  const team = {
    id: "team-1",
    member: { id: "member-1", role: "owner", has_billing_access: true },
  };
  vi.mocked(useTeam).mockReturnValue({
    team,
    teamMember: team.member,
    setTeam,
  } as unknown as ReturnType<typeof useTeam>);
  const user = userEvent.setup();
  render(
    <MemberRowDropdownMenuDialog
      member={{ id: "member-2", role: "owner" } as TeamMember}
    />,
  );

  await user.click(screen.getByRole("button", { name: "Open menu" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Reassign Billing Access" }),
  );
  await user.click(await screen.findByRole("button", { name: "Reassign" }));

  await waitFor(() =>
    expect(setTeam).toHaveBeenCalledWith({
      ...team,
      member: { ...team.member, has_billing_access: false },
    }),
  );
});

it("lets an owner edit and remove a member", async () => {
  mockRole("owner");
  const user = userEvent.setup();
  renderMenu();

  await user.click(screen.getByRole("button", { name: "Open menu" }));

  expect(
    await screen.findByRole("menuitem", { name: "Edit" }),
  ).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "Delete" })).toBeInTheDocument();
});

async function saveRole() {
  mockRole("owner");
  const user = userEvent.setup();
  renderMenu();
  await user.click(screen.getByRole("button", { name: "Open menu" }));
  await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
  await user.click(await screen.findByRole("button", { name: "Save" }));
}

it("closes the role dialog after saving", async () => {
  vi.mocked(updateTeamMember).mockResolvedValue(undefined as never);
  await saveRole();

  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
});

it("keeps the role dialog open when saving fails", async () => {
  const error = vi.spyOn(toast, "error");
  vi.mocked(updateTeamMember).mockRejectedValue(new Error("Not saved"));
  await saveRole();

  await waitFor(() => expect(error).toHaveBeenCalled());
  expect(screen.getByRole("dialog")).toBeInTheDocument();
});

// The dialog must always start from the role the member has now. Otherwise Save applies a choice
// that was cancelled, or puts back a role that was changed somewhere else.
describe("the role the dialog opens with", () => {
  // The options of the role list need these, and jsdom doesn't have them.
  beforeAll(() => {
    Element.prototype.hasPointerCapture = () => false;
    Element.prototype.scrollIntoView = () => {};
  });

  async function openRoleDialog(user: UserEvent) {
    await user.click(screen.getByRole("button", { name: "Open menu" }));
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    return screen.findByRole("combobox", { name: "Role" });
  }

  it("forgets a choice that was cancelled", async () => {
    mockRole("owner");
    const user = userEvent.setup();
    renderMenu();

    // Choose another role, then close the dialog without saving.
    await user.click(await openRoleDialog(user));
    await user.click(await screen.findByRole("option", { name: "Guest" }));
    expect(screen.getByRole("combobox", { name: "Role" })).toHaveTextContent(
      "Guest",
    );
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    // The dialog shows the member's own role again.
    expect(await openRoleDialog(user)).toHaveTextContent("Owner");
  });

  it("shows a role that was changed somewhere else", async () => {
    mockRole("owner");
    const user = userEvent.setup();
    const { rerender } = renderMenu();

    // The member list was loaded again, and the member now has another role.
    rerender(
      <MemberRowDropdownMenuDialog
        member={{ id: "member-2", role: "guest" } as TeamMember}
      />,
    );

    expect(await openRoleDialog(user)).toHaveTextContent("Guest");
  });

  it("can't be opened with the old role right after saving", async () => {
    mockRole("owner");
    vi.mocked(updateTeamMember).mockResolvedValue(undefined as never);
    const saved = vi.spyOn(toast, "success").mockClear();
    const user = userEvent.setup();

    // The member comes from a list, as on the page. After the save the list is loaded again,
    // and that answer waits until the test sends it.
    let sendNewList!: (member: TeamMember) => void;
    const loadMember = vi
      .fn<() => Promise<TeamMember>>()
      .mockResolvedValueOnce({ id: "member-2", role: "owner" } as TeamMember)
      .mockReturnValueOnce(new Promise((resolve) => (sendNewList = resolve)));
    function MemberList() {
      const { data } = useQuery({
        queryKey: [{ key: "team-team-members" }],
        queryFn: loadMember,
      });
      return data ? <MemberRowDropdownMenuDialog member={data} /> : null;
    }
    render(<MemberList />);
    await screen.findByRole("button", { name: "Open menu" });

    // Save another role. The dialog stays open while the list is loading.
    await user.click(await openRoleDialog(user));
    await user.click(await screen.findByRole("option", { name: "Guest" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(loadMember).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    // Closing it by hand doesn't help: Edit is off until the new role is there.
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await user.click(screen.getByRole("button", { name: "Open menu" }));
    expect(
      await screen.findByRole("menuitem", { name: "Edit" }),
    ).toHaveAttribute("aria-disabled", "true");
    await user.keyboard("{Escape}");

    // The list arrives, and the dialog opens with the saved role.
    sendNewList({ id: "member-2", role: "guest" } as TeamMember);
    await waitFor(() => expect(saved).toHaveBeenCalled());
    expect(await openRoleDialog(user)).toHaveTextContent("Guest");
  });
});

it.each(["member", "guest", null] as const)(
  "shows no member menu to %s",
  (role) => {
    mockRole(role);
    renderMenu();

    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  },
);

function mockRole(role: TeamMemberRole | null) {
  const member = role && { id: "member-1", role, has_billing_access: true };
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", member },
    teamMember: member,
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

function renderMenu() {
  return render(
    <MemberRowDropdownMenuDialog
      member={{ id: "member-2", role: "owner" } as TeamMember}
    />,
  );
}
