import { client } from "@/lib/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { boardTaskList } from "../task-queries";

afterEach(() => vi.restoreAllMocks());

function mockTasks(totals: Record<string, number>) {
  return vi.spyOn(client, "GET").mockImplementation((async (
    _path: string,
    options: { params: { query: { workflow_status_ids?: string[] } } },
  ) => {
    const column = options.params.query.workflow_status_ids?.join();
    const total = column
      ? totals[column]
      : Object.values(totals).reduce((sum, count) => sum + count, 0);
    return {
      data: { data: [{ id: `${column ?? "any"}-1` }], meta: { total } },
    };
  }) as never);
}

describe("boardTaskList", () => {
  it("needs one request when the whole board fits", async () => {
    const get = mockTasks({ todo: 60, done: 40 });

    const result = await boardTaskList("token", "project", ["todo", "done"], "fix");

    expect(result.tasks.map((task) => task.id)).toEqual(["any-1"]);
    expect(result.hasHiddenTasks).toBe(false);
    expect(get).toHaveBeenCalledTimes(1);
    expect(get.mock.calls[0]?.[1]).toMatchObject({
      params: {
        query: { q: "fix", sort_by: "rank", sort_order: "asc", per_page: 100 },
      },
    });
  });

  it("loads every column on its own otherwise, so a full one cannot hide another", async () => {
    mockTasks({ todo: 150, done: 1 });

    const result = await boardTaskList("token", "project", ["todo", "done"], "");

    expect(result.tasks.map((task) => task.id)).toEqual(["todo-1", "done-1"]);
    expect(result.hasHiddenTasks).toBe(true);
  });

  it("reports no hidden tasks when every column fits", async () => {
    mockTasks({ todo: 100, done: 100 });

    const result = await boardTaskList("token", "project", ["todo", "done"], "");

    expect(result.hasHiddenTasks).toBe(false);
  });
});
