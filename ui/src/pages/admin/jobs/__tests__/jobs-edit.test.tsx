import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  adminJobQueries: { getJob: vi.fn(), updateJob: vi.fn() },
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useParams: () => ({ jobId: "job-1" }),
}));

import { adminJobQueries } from "@/lib/api";
import JobsEdit from "../jobs-edit";

type Job = Awaited<ReturnType<typeof adminJobQueries.getJob>>;

function openJob(status: Job["status"]) {
  vi.mocked(adminJobQueries.getJob).mockResolvedValue({
    id: "job-1",
    kind: "email",
    unique_key: null,
    payload: "{}",
    status,
    run_after: "2027-01-01T00:00:00Z",
    attempts: 0,
    max_attempts: 3,
    last_error: null,
  } as Job);
  render(<JobsEdit />);
}

beforeEach(() => {
  vi.resetAllMocks();
  // The list of statuses needs these, and jsdom doesn't have them.
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});

// Without the right value, the form refuses the status and doesn't say so.
it("saves the status Processing", async () => {
  const user = userEvent.setup();
  openJob("failed");

  await user.click(await screen.findByRole("combobox"));
  await user.click(await screen.findByRole("option", { name: "Processing" }));
  await user.click(screen.getByRole("button", { name: "Submit" }));

  await waitFor(() =>
    expect(adminJobQueries.updateJob).toHaveBeenCalledExactlyOnceWith(
      "test-access-token",
      "job-1",
      expect.objectContaining({ status: "processing" }),
    ),
  );
});

// A running job must not look like one without a status.
it("shows the status of a running job", async () => {
  openJob("processing");

  expect(await screen.findByRole("combobox")).toHaveTextContent("Processing");
});
