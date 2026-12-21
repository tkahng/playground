import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";
import { ApiError } from "@/lib/error";

// Stable objects: the page resets its form whenever the team object changes.
const { setTeam, teamContext, auth } = vi.hoisted(() => {
  const setTeam = vi.fn();
  return {
    setTeam,
    teamContext: {
      team: { id: "team-1", name: "Acme", slug: "acme" },
      teamMember: { role: "owner" } as { role: string } | null,
      setTeam,
    },
    auth: { user: { tokens: { access_token: "token" } } },
  };
});
vi.mock("@/hooks/use-team", () => ({ useTeam: () => teamContext }));
vi.mock("@/hooks/use-auth-provider", () => ({ useAuthProvider: () => auth }));
vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/lib/api", () => ({ deleteUser: vi.fn() }));
vi.mock("@/lib/team-queries", () => ({
  deleteTeam: vi.fn(),
  updateTeam: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import { deleteUser } from "@/lib/api";
import { deleteTeam } from "@/lib/team-queries";
import { toast } from "sonner";
import TeamSettingsPage from "../settings/team-general-settings";

beforeEach(() => {
  vi.clearAllMocks();
  teamContext.teamMember = { role: "owner" };
});

describe("Team settings per role", () => {
  it("lets an owner rename and delete the team", async () => {
    render(<TeamSettingsPage />);

    expect(await screen.findByLabelText("Name")).toBeEnabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Delete Team" }),
    ).toBeInTheDocument();
  });

  it.each([{ role: "member" }, { role: "guest" }, null])(
    "shows the team name without actions to %o",
    async (teamMember) => {
      teamContext.teamMember = teamMember;
      render(<TeamSettingsPage />);

      const name = await screen.findByLabelText("Name");
      expect(name).toHaveValue("Acme");
      expect(name).toBeDisabled();
      expect(screen.queryByRole("button")).not.toBeInTheDocument();
      expect(screen.queryByText("Danger Zone")).not.toBeInTheDocument();
    },
  );
});

describe("Delete Team", () => {

  it("asks first, then deletes the team and not the account", async () => {
    const user = userEvent.setup();
    render(<TeamSettingsPage />);

    await user.click(await screen.findByRole("button", { name: "Delete Team" }));
    expect(deleteUser).not.toHaveBeenCalled();
    expect(deleteTeam).not.toHaveBeenCalled();

    await user.click(await screen.findByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(deleteTeam).toHaveBeenCalledWith("token", "team-1"),
    );
    expect(deleteUser).not.toHaveBeenCalled();
    await waitFor(() => expect(setTeam).toHaveBeenCalledWith(null));
  });

  it("shows why a team can't be deleted", async () => {
    vi.mocked(deleteTeam).mockRejectedValue(new ApiError("has a plan"));
    const user = userEvent.setup();
    render(<TeamSettingsPage />);

    await user.click(await screen.findByRole("button", { name: "Delete Team" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("has a plan"));
    expect(setTeam).not.toHaveBeenCalled();
  });
});
