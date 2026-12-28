import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useParams: () => ({ taskId: "task-1" }),
}));

vi.mock("@/lib/task-queries", () => ({
  findTaskById: vi.fn(),
  updateTask: vi.fn(),
}));

vi.mock("@/lib/team-queries", () => ({ getTeamTeamMembers: vi.fn() }));

vi.mock("@/lib/task-comment-queries", () => ({
  createTaskComment: vi.fn(),
  deleteTaskComment: vi.fn(),
  listTaskComments: vi.fn(),
  updateTaskComment: vi.fn(),
}));

import { useTeam } from "@/hooks/use-team";
import { createTaskComment, listTaskComments } from "@/lib/task-comment-queries";
import { findTaskById, updateTask } from "@/lib/task-queries";
import { getTeamTeamMembers } from "@/lib/team-queries";
import { TeamMemberRole } from "@/schema.types";
import TaskEdit from "../projects/tasks/task-edit";

function setRole(role: TeamMemberRole | null) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: role && { id: "member-1", team_id: "team-1", role },
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

const task = {
  id: "task-1",
  project_id: "project-1",
  name: "Write docs",
  description: "For the API",
  status: "in_progress",
  assignee_id: "member-2",
  end_at: "2026-03-04T00:00:00Z",
  rank: 0,
  parent_id: null,
  reporter_id: null,
  start_at: null,
};

describe("TaskEdit", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(findTaskById).mockResolvedValue(task as never);
    vi.mocked(getTeamTeamMembers).mockResolvedValue({
      data: [{ id: "member-2", user: { email: "ada@example.com" } }],
      meta: { total: 1 },
    } as never);
    vi.mocked(listTaskComments).mockResolvedValue([]);
  });

  it.each(["owner", "member"] as const)("lets %s edit the task", async (role) => {
    setRole(role);
    render(<TaskEdit />);

    expect(await screen.findByLabelText("Name")).toBeEnabled();
    expect(screen.getByLabelText("Description")).toBeEnabled();
    expect(screen.getByRole("heading", { name: "Edit Task" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Update Task" }),
    ).toBeInTheDocument();
  });

  it("shows a guest the task without inputs or a save button", async () => {
    setRole("guest");
    render(<TaskEdit />);

    expect(
      await screen.findByRole("heading", { name: "Write docs" }),
    ).toBeInTheDocument();
    expect(screen.getByText("For the API")).toBeInTheDocument();
    expect(screen.getByText("In Progress")).toBeInTheDocument();
    expect(screen.getByText("March 4th, 2026")).toBeInTheDocument();
    expect(screen.getByText("ada@example.com")).toBeInTheDocument();

    expect(screen.queryByText("Edit Task")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Name")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Description")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Update Task" }),
    ).not.toBeInTheDocument();
    // The comment box is the only input, and its button the only action.
    expect(screen.getAllByRole("textbox")).toHaveLength(1);
    expect(screen.getAllByRole("button")).toHaveLength(1);
  });

  it("shows a guest which values are not set", async () => {
    setRole("guest");
    vi.mocked(findTaskById).mockResolvedValue({
      ...task,
      description: null,
      assignee_id: null,
      end_at: null,
    } as never);
    render(<TaskEdit />);

    expect(await screen.findByText("No description")).toBeInTheDocument();
    expect(screen.getByText("No end date")).toBeInTheDocument();
    expect(screen.getByText("Unassigned")).toBeInTheDocument();
  });

  it.each(["owner", "member", "guest"] as const)(
    "lets %s comment",
    async (role) => {
      setRole(role);
      const user = userEvent.setup();
      render(<TaskEdit />);

      await user.type(
        await screen.findByPlaceholderText(/add a comment/i),
        "Looks good",
      );
      await user.click(screen.getByRole("button", { name: "Comment" }));

      await waitFor(() =>
        expect(createTaskComment).toHaveBeenCalledWith(
          "test-access-token",
          "task-1",
          { content: "Looks good" },
        ),
      );
    },
  );

  it("shows the task without actions when the role is unknown", async () => {
    setRole(null);
    render(<TaskEdit />);

    expect(
      await screen.findByRole("heading", { name: "Write docs" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  // The server keeps the task in its column when the status is unchanged and no column is sent.
  it("saves a new name without choosing a column, and shows it", async () => {
    setRole("owner");
    const user = userEvent.setup();
    render(<TaskEdit />);

    // The server returns the new name once the task is saved.
    vi.mocked(updateTask).mockImplementation(async () => {
      vi.mocked(findTaskById).mockResolvedValue({
        ...task,
        name: "Write better docs",
      } as never);
      return undefined as never;
    });

    // Rename the task and save.
    const name = await screen.findByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Write better docs");
    await user.click(screen.getByRole("button", { name: "Update Task" }));

    // The heading comes from the loaded task, so it changes only if the page loads it again.
    expect(
      await screen.findByRole("heading", { name: "Write better docs" }),
    ).toBeInTheDocument();
    expect(updateTask).toHaveBeenCalledWith(
      "test-access-token",
      "task-1",
      expect.objectContaining({
        name: "Write better docs",
        status: "in_progress",
        workflow_status_id: null,
      }),
    );
  });

  it("shows who wrote each comment", async () => {
    setRole("owner");
    const comment = {
      task_id: "task-1",
      created_at: "2026-03-04T00:00:00Z",
      updated_at: "2026-03-04T00:00:00Z",
    };
    // One author with a name, one with only an email, and one who left the team.
    vi.mocked(listTaskComments).mockResolvedValue([
      {
        ...comment,
        id: "comment-1",
        content: "one",
        created_by_member: { user: { name: "Ada", email: "ada@example.com" } },
      },
      {
        ...comment,
        id: "comment-2",
        content: "two",
        created_by_member: { user: { name: null, email: "bob@example.com" } },
      },
      {
        ...comment,
        id: "comment-3",
        content: "three",
        created_by_member: { active: false },
      },
    ] as never);
    render(<TaskEdit />);

    expect(await screen.findByText("Ada")).toBeInTheDocument();
    expect(screen.getByText("bob@example.com")).toBeInTheDocument();
    expect(screen.getByText("Former member")).toBeInTheDocument();
  });
});
