import { Dialog } from "@/components/ui/dialog";
import { EditProjectTaskDialog } from "@/pages/teams/projects/tasks/edit-project-task-dialog";
import TaskEdit from "@/pages/teams/projects/tasks/task-edit";
import { Task } from "@/schema.types";
import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({
  useTeam: () => ({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: { id: "member-1", team_id: "team-1", role: "owner" },
    setTeam: vi.fn(),
  }),
}));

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
  listTaskComments: vi.fn().mockResolvedValue([]),
}));

import { findTaskById } from "@/lib/task-queries";
import { getTeamTeamMembers } from "@/lib/team-queries";

const task = {
  id: "task-1",
  project_id: "project-1",
  name: "Write docs",
  description: null,
  status: "todo",
  assignee_id: null,
  rank: 0,
} as unknown as Task;

beforeAll(() => {
  // The member list needs these, and jsdom doesn't have them.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = () => {};
});

beforeEach(() => {
  vi.mocked(findTaskById).mockResolvedValue(task as never);
  // Neither email contains the member's name.
  vi.mocked(getTeamTeamMembers).mockResolvedValue({
    data: [
      { id: "member-1", user: { name: "Grace", email: "first@example.com" } },
      { id: "member-2", user: { name: "Linus", email: "second@example.com" } },
    ],
    meta: { total: 2 },
  } as never);
});

// A task's assignee is chosen in two places: the task's own page, and the dialog on the board.
// People know their colleagues by name, so both must find a member by it, and not only by email.
describe.each([
  ["the task page", () => <TaskEdit />],
  [
    "the board's dialog",
    () => (
      <Dialog open>
        <EditProjectTaskDialog task={task} />
      </Dialog>
    ),
  ],
])("the assignee picker on %s", (_, page) => {
  it.each([
    ["name", "linus"],
    ["email", "second@"],
  ])("finds a member by %s", async (_, search) => {
    const user = userEvent.setup();
    render(page());

    // Open the picker. It lists every member.
    await user.click(await screen.findByText("Select assignee"));
    expect(
      await screen.findByRole("option", { name: "first@example.com" }),
    ).toBeInTheDocument();

    // Only the member that matches is left.
    await user.type(screen.getByPlaceholderText("Search assignee..."), search);
    expect(
      await screen.findByRole("option", { name: "second@example.com" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("option", { name: "first@example.com" }),
    ).not.toBeInTheDocument();
  });
});
