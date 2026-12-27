import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn(() => ({})) }));

import { KanbanBoard } from "@/components/board/kanban-board";
import type { Task } from "@/components/board/task-card";
import type { WorkflowStatus } from "@/schema.types";

const statuses = [
  { id: "todo", name: "Todo" },
  { id: "done", name: "Done" },
] as WorkflowStatus[];

const card = (id: string, workflowStatusId = "todo") =>
  ({ id, name: id, workflowStatusId, content: null, rank: 0, task: {} }) as Task;

it("shows cards and columns that arrive after the first render", () => {
  const board = (cards: Task[], workflowStatuses: WorkflowStatus[]) => (
    <KanbanBoard
      projectId="project-1"
      cards={cards}
      workflowStatuses={workflowStatuses}
    />
  );
  const first = [card("Write"), card("Ship", "done")];
  const { rerender } = render(board(first, statuses.slice(0, 1)));
  expect(screen.getByText("Write")).toBeInTheDocument();
  expect(screen.queryByText("Ship")).not.toBeInTheDocument();

  rerender(board(first, statuses));
  expect(screen.getByText("Ship")).toBeInTheDocument();

  rerender(board([card("Review")], statuses));
  expect(screen.getByText("Review")).toBeInTheDocument();
  expect(screen.queryByText("Write")).not.toBeInTheDocument();
});
