import { render } from "@/test/test-utils";
import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useParams: () => ({ teamSlug: "acme", projectId: "project-1" }),
}));

vi.mock("@/lib/task-queries", () => ({
  BOARD_COLUMN_LIMIT: 100,
  boardTaskList: vi.fn(),
  createTask: vi.fn(),
  taskProjectGet: vi.fn(),
  taskProjectUpdate: vi.fn(),
  updateTask: vi.fn(),
  updateTaskPositionStatus: vi.fn(),
  workflowList: vi.fn(),
  workflowStatusCreate: vi.fn(),
  workflowStatusDelete: vi.fn(),
  workflowStatusReorder: vi.fn(),
  workflowStatusUpdate: vi.fn(),
}));

vi.mock("@/lib/team-queries", () => ({ getTeamTeamMembers: vi.fn() }));

import { useTeam } from "@/hooks/use-team";
import {
  boardTaskList,
  taskProjectGet,
  taskProjectUpdate,
  updateTask,
  workflowList,
} from "@/lib/task-queries";
import { getTeamTeamMembers } from "@/lib/team-queries";
import { TeamMemberRole } from "@/schema.types";
import ProjectEdit from "../projects/project-edit";

function setRole(role: TeamMemberRole | null) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: role && { id: "member-1", team_id: "team-1", role },
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

const button = (name: string) => screen.queryByRole("button", { name });

describe("ProjectEdit", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setRole("owner");
    vi.mocked(taskProjectGet).mockResolvedValue({
      id: "project-1",
      team_id: "team-1",
      workflow_id: "workflow-1",
      name: "Launch",
      description: "",
      status: "todo",
      rank: 0,
    } as never);
    vi.mocked(workflowList).mockResolvedValue([
      {
        id: "workflow-1",
        statuses: [{ id: "todo", name: "Backlog", category: "todo" }],
      },
    ] as never);
    vi.mocked(boardTaskList).mockResolvedValue({
      tasks: [
        {
          id: "task-1",
          project_id: "project-1",
          name: "Write docs",
          description: "For the API",
          status: "in_progress",
          workflow_status_id: "todo",
          assignee_id: "member-2",
          end_at: "2026-03-04T00:00:00Z",
          parent_id: null,
          reporter_id: null,
          start_at: null,
        },
      ],
      hasHiddenTasks: false,
    } as never);
    vi.mocked(getTeamTeamMembers).mockResolvedValue({
      data: [{ id: "member-2", user: { email: "ada@example.com" } }],
      meta: { total: 1 },
    } as never);
  });

  it("shows an error instead of an empty board when the columns fail to load", async () => {
    vi.mocked(workflowList).mockRejectedValue(new Error("Forbidden"));

    render(<ProjectEdit />);

    expect(
      await screen.findByText("Could not load the board: Forbidden"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Backlog")).not.toBeInTheDocument();
  });

  it.each([
    { role: "owner", canEdit: true, canManageColumns: true },
    { role: "member", canEdit: true, canManageColumns: false },
    { role: "guest", canEdit: false, canManageColumns: false },
    { role: null, canEdit: false, canManageColumns: false },
  ] as const)(
    "shows $role the board and only the actions they can use",
    async ({ role, canEdit, canManageColumns }) => {
      setRole(role);
      render(<ProjectEdit />);

      expect(await screen.findByText("Backlog")).toBeInTheDocument();
      expect(screen.getByText(/Write docs/)).toBeInTheDocument();
      expect(!!button("Manage columns")).toBe(canManageColumns);
      expect(!!button("Edit Project")).toBe(canEdit);
      expect(!!button("Add Task to Project")).toBe(canEdit);
      expect(!!button("Move card")).toBe(canEdit);
    },
  );

  it.each(["owner", "member"] as const)(
    "opens an editable task for %s",
    async (role) => {
      setRole(role);
      render(<ProjectEdit />);

      fireEvent.doubleClick(await screen.findByText(/Write docs/));

      expect(await screen.findByLabelText("Name")).toHaveValue("Write docs");
      expect(button("Update Task")).toBeInTheDocument();
    },
  );

  it("opens a read-only task for a guest", async () => {
    setRole("guest");
    render(<ProjectEdit />);

    fireEvent.doubleClick(await screen.findByText(/Write docs/));

    const dialog = await screen.findByRole("dialog");
    expect(await screen.findByText("ada@example.com")).toBeInTheDocument();
    expect(dialog).toHaveTextContent("Write docs");
    expect(dialog).toHaveTextContent("For the API");
    expect(dialog).toHaveTextContent("In Progress");
    expect(dialog).toHaveTextContent("March 4th, 2026");
    expect(screen.getByRole("link", { name: "View Task" })).toHaveAttribute(
      "href",
      "/teams/acme/projects/project-1/tasks/task-1",
    );
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    expect(button("Update Task")).not.toBeInTheDocument();
  });

  it("opens the column settings for an owner", async () => {
    const user = userEvent.setup();
    render(<ProjectEdit />);

    await user.click(
      await screen.findByRole("button", { name: "Manage columns" }),
    );

    expect(await screen.findByText("Workflow columns")).toBeInTheDocument();
    expect(button("Add status")).toBeInTheDocument();
  });

  it("shows the new project name after an edit", async () => {
    const user = userEvent.setup();
    render(<ProjectEdit />);

    // The server returns the new name once the project is saved.
    vi.mocked(taskProjectUpdate).mockImplementation(async () => {
      const project = await taskProjectGet("token", "project-1");
      vi.mocked(taskProjectGet).mockResolvedValue({
        ...project,
        name: "Relaunch",
      });
      return undefined as never;
    });

    // Rename the project and save.
    await user.click(
      await screen.findByRole("button", { name: "Edit Project" }),
    );
    const name = await screen.findByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Relaunch");
    await user.click(screen.getByRole("button", { name: /update project/i }));

    expect(
      await screen.findByRole("heading", { name: "Relaunch" }),
    ).toBeInTheDocument();
  });

  // The server keeps the task in its column when the status is unchanged and no column is sent.
  it("saves a task from the board without choosing a column, and shows it", async () => {
    const user = userEvent.setup();
    render(<ProjectEdit />);

    // The server returns the new name once the task is saved.
    vi.mocked(updateTask).mockImplementation(async () => {
      const board = await boardTaskList("token", "project-1", [], "");
      vi.mocked(boardTaskList).mockResolvedValue({
        ...board,
        tasks: [{ ...board.tasks[0], name: "Write better docs" }],
      } as never);
      return undefined as never;
    });

    // Rename the task in its dialog and save.
    fireEvent.doubleClick(await screen.findByText(/Write docs/));
    const name = await screen.findByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Write better docs");
    await user.click(screen.getByRole("button", { name: "Update Task" }));

    expect(await screen.findByText(/Write better docs/)).toBeInTheDocument();
    expect(updateTask).toHaveBeenCalledWith(
      "test-access-token",
      "task-1",
      expect.objectContaining({
        status: "in_progress",
        workflow_status_id: null,
      }),
    );
  });
});
