import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  adminStripeSubscriptions: vi.fn().mockResolvedValue({ meta: { total: 0 } }),
  getStats: vi.fn(),
  userPaginate: vi.fn(),
}));

import { getStats, userPaginate } from "@/lib/api";
import AdminDashboardPage from "../admin-dashboard";

type Counts = { done: number; total: number };

/** Answers the page's requests with these numbers. */
function mockNumbers(users: Counts, tasks: Counts, projects: Counts) {
  vi.mocked(getStats).mockResolvedValue({
    task_stats: {
      completed_tasks: tasks.done,
      total_tasks: tasks.total,
      completed_projects: projects.done,
      total_projects: projects.total,
    },
  });
  // The page counts verified users with a second, filtered request.
  vi.mocked(userPaginate).mockImplementation(
    async (_token, filter) =>
      ({
        meta: { total: filter?.email_verified ? users.done : users.total },
      }) as Awaited<ReturnType<typeof userPaginate>>,
  );
}

/** How far the bar under these numbers is moved to the left: 100% is an empty bar. */
async function barOffset(numbers: string) {
  const text = await screen.findByText(numbers);
  const bar = text.parentElement!.querySelector<HTMLElement>(
    "[data-slot=progress-indicator]",
  );
  return bar!.style.transform;
}

beforeEach(() => {
  vi.clearAllMocks();
});

// Each bar must show the same share as the numbers above it.
describe("Admin overview", () => {
  it("fills each bar from its own numbers", async () => {
    // Three different shares, so a bar that uses another card's numbers is noticed.
    mockNumbers(
      { done: 3, total: 4 },
      { done: 1, total: 5 },
      { done: 1, total: 2 },
    );
    render(<AdminDashboardPage />);

    expect(await barOffset("3 / 4")).toBe("translateX(-25%)");
    expect(await barOffset("1 / 5")).toBe("translateX(-80%)");
  });

  // Dividing by a total of 0 gives no number, which must not show as a full bar.
  it("shows empty bars when there is nothing to count", async () => {
    mockNumbers(
      { done: 0, total: 0 },
      { done: 0, total: 0 },
      { done: 0, total: 0 },
    );
    render(<AdminDashboardPage />);

    await screen.findAllByText("0 / 0");
    const bars = document.querySelectorAll<HTMLElement>(
      "[data-slot=progress-indicator]",
    );
    expect([...bars].map((bar) => bar.style.transform)).toEqual([
      "translateX(-100%)",
      "translateX(-100%)",
    ]);
  });
});
