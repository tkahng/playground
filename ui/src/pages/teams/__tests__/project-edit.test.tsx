import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({
  useTeam: () => ({ team: { id: "team-1", name: "Acme", slug: "acme" } }),
}));

vi.mock("@/hooks/use-project", () => ({
  useProject: () => ({
    data: {
      id: "project-1",
      team_id: "team-1",
      workflow_id: "workflow-1",
      name: "Launch",
    },
    isLoading: false,
    error: null,
  }),
}));

vi.mock("@/lib/task-queries", () => ({
  BOARD_COLUMN_LIMIT: 100,
  boardTaskList: vi.fn(),
  workflowList: vi.fn(),
}));

vi.mock("@/components/board/kanban-board", () => ({
  KanbanBoard: ({
    workflowStatuses,
    cards,
  }: {
    workflowStatuses: { name: string }[];
    cards: { name: string }[];
  }) => (
    <div data-testid="board">
      {[...workflowStatuses, ...cards].map((item) => item.name).join(", ")}
    </div>
  ),
}));

vi.mock("@/components/board/workflow-settings-panel", () => ({
  WorkflowSettingsPanel: () => null,
}));

vi.mock("../projects/edit-project-dialog", () => ({
  ProjectEditDialog: () => null,
}));

import { boardTaskList, workflowList } from "@/lib/task-queries";
import ProjectEdit from "../projects/project-edit";

describe("ProjectEdit", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("shows the project's columns and tasks", async () => {
    vi.mocked(workflowList).mockResolvedValue([
      { id: "workflow-1", statuses: [{ id: "todo", name: "Todo" }] },
    ] as never);
    vi.mocked(boardTaskList).mockResolvedValue({
      tasks: [{ id: "task-1", name: "Write docs", workflow_status_id: "todo" }],
      hasHiddenTasks: false,
    } as never);

    render(<ProjectEdit />);

    expect(await screen.findByText("Todo, Write docs")).toBeInTheDocument();
  });

  it("shows an error instead of an empty board when the columns fail to load", async () => {
    vi.mocked(workflowList).mockRejectedValue(new Error("Forbidden"));

    render(<ProjectEdit />);

    expect(
      await screen.findByText("Could not load the board: Forbidden"),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("board")).not.toBeInTheDocument();
  });
});
