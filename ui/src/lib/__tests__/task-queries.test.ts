import { client } from "@/lib/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { boardTaskList } from "../task-queries";

afterEach(() => vi.restoreAllMocks());

function mockColumns(totals: Record<string, number>) {
  return vi.spyOn(client, "GET").mockImplementation((async (
    _path: string,
    options: { params: { query: { workflow_status_ids: string[] } } },
  ) => {
    const column = options.params.query.workflow_status_ids.join();
    return {
      data: { data: [{ id: `${column}-1` }], meta: { total: totals[column] } },
    };
  }) as never);
}

describe("boardTaskList", () => {
  it("loads every column on its own, so a full one cannot hide another", async () => {
    const get = mockColumns({ todo: 150, done: 1 });

    const result = await boardTaskList("token", "project", ["todo", "done"], "fix");

    expect(result.tasks.map((task) => task.id)).toEqual(["todo-1", "done-1"]);
    expect(result.hasHiddenTasks).toBe(true);
    expect(get).toHaveBeenCalledTimes(2);
    expect(get.mock.calls[0]?.[1]).toMatchObject({
      params: {
        query: { q: "fix", sort_by: "rank", sort_order: "asc", per_page: 100 },
      },
    });
  });

  it("reports no hidden tasks when every column fits", async () => {
    mockColumns({ todo: 100 });

    const result = await boardTaskList("token", "project", ["todo"], "");

    expect(result.hasHiddenTasks).toBe(false);
  });
});
