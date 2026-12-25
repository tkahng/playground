import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("@/lib/task-queries", () => ({
  taskProjectList: vi.fn(),
  deleteTaskProject: vi.fn(),
  taskProjectCreate: vi.fn(),
  taskProjectCreateWithAi: vi.fn(),
}));

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
}));

import { useTeam } from "@/hooks/use-team";
import { deleteTaskProject, taskProjectList } from "@/lib/task-queries";
import { TeamMemberRole } from "@/schema.types";
import TeamDashboard from "../dashboard";

function mockProjects(
  projects: { id: string; name: string; [key: string]: unknown }[] = [],
  total = projects.length,
) {
  vi.mocked(taskProjectList).mockResolvedValue({
    data: projects,
    meta: { total, page: 0, per_page: 6 },
  } as never);
}

function setRole(role: TeamMemberRole | null) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: role && { id: "member-1", team_id: "team-1", role },
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

function renderDashboard() {
  return render(
    <TeamDashboard />,
  );
}

describe("TeamDashboard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setRole("owner");
  });

  describe("empty state — no projects", () => {
    it("shows 'No projects yet' heading", async () => {
      mockProjects([]);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getByText("No projects yet")).toBeInTheDocument();
      });
    });

    it("shows descriptive empty-state text", async () => {
      mockProjects([]);
      renderDashboard();
      await waitFor(() => {
        expect(
          screen.getByText(/create a project to start managing tasks/i),
        ).toBeInTheDocument();
      });
    });

    it("shows create project buttons in the empty state", async () => {
      mockProjects([]);
      renderDashboard();
      // Both the header toolbar and the empty state render these buttons;
      // assert at least one of each is present.
      await waitFor(() => {
        expect(
          screen.getAllByRole("button", { name: /new project/i }).length,
        ).toBeGreaterThan(0);
        expect(
          screen.getAllByRole("button", { name: /create project with ai/i }).length,
        ).toBeGreaterThan(0);
      });
    });

    it("does not render project cards", async () => {
      mockProjects([]);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getByText("No projects yet")).toBeInTheDocument();
        expect(
          screen.queryByRole("button", { name: "Open menu" }),
        ).not.toBeInTheDocument();
      });
    });
  });

  describe("populated state — projects exist", () => {
    const fakeProjects = [
      { id: "p-1", name: "Apollo", status: "todo", created_at: "", updated_at: "" },
      { id: "p-2", name: "Artemis", status: "todo", created_at: "", updated_at: "" },
    ];

    it("renders a card for each project", async () => {
      mockProjects(fakeProjects);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getAllByRole("link")).toHaveLength(2);
      });
    });

    it("shows project names", async () => {
      mockProjects(fakeProjects);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getByText("Apollo")).toBeInTheDocument();
        expect(screen.getByText("Artemis")).toBeInTheDocument();
      });
    });

    it("does not show the empty state heading", async () => {
      mockProjects(fakeProjects);
      renderDashboard();
      await waitFor(() => {
        expect(screen.queryByText("No projects yet")).not.toBeInTheDocument();
      });
    });

    it("renders pagination", async () => {
      mockProjects(fakeProjects, 12);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument();
      });
    });
  });

  describe("team header", () => {
    it("shows the team name", async () => {
      mockProjects([]);
      renderDashboard();
      await waitFor(() => {
        expect(screen.getByText("Acme")).toBeInTheDocument();
      });
    });
  });

  describe("actions per role", () => {
    const projects = [
      { id: "p-1", name: "Apollo", status: "todo", created_at: "", updated_at: "" },
    ];
    const roles = [
      { role: "owner", canEdit: true, canInvite: true },
      { role: "member", canEdit: true, canInvite: false },
      { role: "guest", canEdit: false, canInvite: false },
      { role: null, canEdit: false, canInvite: false },
    ] as const;

    it.each(roles)(
      "shows $role only what they can use on a list of projects",
      async ({ role, canEdit, canInvite }) => {
        setRole(role);
        mockProjects(projects);
        renderDashboard();

        expect(await screen.findByText("Apollo")).toBeInTheDocument();
        const count = (name: string) =>
          screen.queryAllByRole("button", { name }).length;
        expect(count("New Project")).toBe(canEdit ? 1 : 0);
        expect(count("Create Project with AI")).toBe(canEdit ? 1 : 0);
        expect(count("Open menu")).toBe(canEdit ? 1 : 0);
        expect(count("Invite Member")).toBe(canInvite ? 1 : 0);
      },
    );

    it.each(roles)(
      "shows $role only what they can use without projects",
      async ({ role, canEdit }) => {
        setRole(role);
        mockProjects([]);
        renderDashboard();

        expect(await screen.findByText("No projects yet")).toBeInTheDocument();
        const count = (name: string) =>
          screen.queryAllByRole("button", { name }).length;
        expect(count("New Project")).toBe(canEdit ? 2 : 0);
        expect(count("Create Project with AI")).toBe(canEdit ? 2 : 0);
        expect(screen.queryAllByText(/create a project to start/i)).toHaveLength(
          canEdit ? 1 : 0,
        );
      },
    );

    it("lets a member delete a project", async () => {
      setRole("member");
      mockProjects(projects);
      const user = userEvent.setup();
      renderDashboard();

      await user.click(await screen.findByRole("button", { name: "Open menu" }));
      await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
      await user.click(await screen.findByRole("button", { name: "Delete" }));

      await waitFor(() =>
        expect(deleteTaskProject).toHaveBeenCalledWith({
          token: "test-access-token",
          projectId: "p-1",
        }),
      );
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    it("doesn't open the project from a click in the delete dialog", async () => {
      mockProjects(projects);
      const user = userEvent.setup();
      renderDashboard();

      await user.click(await screen.findByRole("button", { name: "Open menu" }));
      await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
      const text = await screen.findByText("This action cannot be undone.");
      const linkClicked = vi.fn();
      // The router follows a link by cancelling the browser's own navigation.
      window.addEventListener("click", (e) => linkClicked(e.defaultPrevented), {
        once: true,
      });
      await user.click(text);

      expect(linkClicked).toHaveBeenCalledWith(false);
    });

    it("lets an owner open the invitation dialog", async () => {
      mockProjects(projects);
      const user = userEvent.setup();
      renderDashboard();

      await user.click(
        await screen.findByRole("button", { name: "Invite Member" }),
      );

      const dialog = await screen.findByRole("dialog", { name: "Invite Member" });
      expect(within(dialog).getByLabelText("Email")).toBeInTheDocument();
    });
  });
});
