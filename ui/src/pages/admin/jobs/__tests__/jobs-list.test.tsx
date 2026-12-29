import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/lib/api", () => ({ adminJobQueries: { getJobs: vi.fn() } }));

import { adminJobQueries } from "@/lib/api";
import JobsListPage from "../jobs-list";

// Protects the whole way from a click to the request: the page goes through the
// address, where it once became NaN and the server refused it.
it("loads the page the admin clicks", async () => {
  // 187 jobs make 19 pages. Each page holds one job, named after the page.
  vi.mocked(adminJobQueries.getJobs).mockImplementation(
    async (_token, params) =>
      ({
        data: [{ id: `job-on-page-${params?.page}`, kind: "email", status: "done" }],
        meta: { total: 187 },
      }) as unknown as Awaited<ReturnType<typeof adminJobQueries.getJobs>>,
  );
  render(<JobsListPage />);
  await screen.findByText("job-on-page-0");

  // Jump to the last page. The API counts from 0, so page 19 is number 18.
  fireEvent.click(screen.getByRole("button", { name: "Go to page 19" }));

  expect(await screen.findByText("job-on-page-18")).toBeInTheDocument();
  expect(adminJobQueries.getJobs).toHaveBeenLastCalledWith(expect.anything(), {
    page: 18,
    per_page: 10,
  });
});
