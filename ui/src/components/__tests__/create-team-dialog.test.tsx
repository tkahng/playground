import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/hooks/use-team", () => ({
  useTeam: vi.fn(() => ({ team: null, setTeam: vi.fn() })),
}));

vi.mock("@/lib/team-queries", () => ({
  createTeam: vi.fn(),
  getUserTeamMembers: vi.fn(),
}));

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
}));

import { useUserTeamMembers } from "@/hooks/use-user-team-members";
import { createTeam, getUserTeamMembers } from "@/lib/team-queries";
import { CreateTeamDialog } from "../create-team-dialog";

function TeamNames() {
  const { data } = useUserTeamMembers();
  return data?.data.map(({ team }) => <p key={team?.id}>{team?.name}</p>);
}

function mockTeams(...names: string[]) {
  vi.mocked(getUserTeamMembers).mockResolvedValue({
    data: names.map((name) => ({ team: { id: name, name } })),
    meta: { total: names.length },
  } as never);
}

function renderDialog(props: React.ComponentProps<typeof CreateTeamDialog> = {}) {
  return render(
    <CreateTeamDialog {...props} />,
  );
}

describe("CreateTeamDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  describe("default trigger", () => {
    it("renders a 'Create Team' button by default", () => {
      renderDialog();
      expect(
        screen.getByRole("button", { name: /create team/i }),
      ).toBeInTheDocument();
    });

    it("default button is disabled when user is not email-verified", () => {
      // mockAuthContext user has no email_verified_at set → disabled
      renderDialog();
      expect(screen.getByRole("button", { name: /create team/i })).toBeDisabled();
    });
  });

  describe("custom trigger prop", () => {
    it("renders the custom trigger element instead of the default button", () => {
      renderDialog({
        trigger: <button>Launch team wizard</button>,
      });
      expect(
        screen.getByRole("button", { name: /launch team wizard/i }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /^create team$/i }),
      ).not.toBeInTheDocument();
    });

    it("custom trigger can be any valid ReactNode", () => {
      renderDialog({
        trigger: <span role="button">Custom span trigger</span>,
      });
      expect(screen.getByRole("button", { name: /custom span trigger/i })).toBeInTheDocument();
    });
  });

  it("adds the new team to the lists on the page", async () => {
    mockTeams("Acme");
    vi.mocked(createTeam).mockImplementation(async () => {
      mockTeams("Acme", "Globex");
      return { id: "team-2", name: "Globex", slug: "globex" } as never;
    });
    const user = userEvent.setup();
    render(
      <>
        <TeamNames />
        <CreateTeamDialog trigger={<button>New</button>} />
      </>,
    );
    expect(await screen.findByText("Acme")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "New" }));
    await user.type(await screen.findByLabelText("Name"), "Globex");
    await user.click(screen.getByRole("button", { name: "Create Team" }));

    expect(await screen.findByText("Globex")).toBeInTheDocument();
  });
});
