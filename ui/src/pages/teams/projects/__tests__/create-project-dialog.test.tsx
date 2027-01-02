import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({
  useTeam: () => ({ team: { id: "team-1", name: "Acme", slug: "acme" } }),
}));
vi.mock("@/lib/task-queries", () => ({ taskProjectCreate: vi.fn() }));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => vi.fn(),
}));

import { taskProjectCreate } from "@/lib/task-queries";
import { CreateProjectDialog } from "../create-project-dialog";

beforeEach(() => {
  vi.mocked(taskProjectCreate).mockReset().mockResolvedValue({} as never);
});

// React warns when a field has no value at first and gets one later. Such a field can lose what
// the user typed.
it("sends the name and description without a React warning", async () => {
  const consoleError = vi.spyOn(console, "error");
  render(<CreateProjectDialog />);

  // Fill in both fields and save.
  await userEvent.click(screen.getByRole("button", { name: "New Project" }));
  await userEvent.type(screen.getByLabelText("Project Name"), "Website");
  await userEvent.type(screen.getByLabelText("Description"), "New design");
  await userEvent.click(screen.getByRole("button", { name: "Create Project" }));

  await waitFor(() =>
    expect(taskProjectCreate).toHaveBeenCalledWith(
      "test-access-token",
      "team-1",
      { name: "Website", description: "New design", status: "todo" },
    ),
  );
  // React reports such a field through console.error.
  expect(consoleError).not.toHaveBeenCalled();
  consoleError.mockRestore();
});

// The description is optional. Left empty, it is not sent, so the project has none instead of an
// empty text.
it("creates a project without a description", async () => {
  render(<CreateProjectDialog />);

  await userEvent.click(screen.getByRole("button", { name: "New Project" }));
  await userEvent.type(screen.getByLabelText("Project Name"), "Website");
  await userEvent.click(screen.getByRole("button", { name: "Create Project" }));

  await waitFor(() =>
    expect(taskProjectCreate).toHaveBeenCalledWith(
      "test-access-token",
      "team-1",
      { name: "Website", description: undefined, status: "todo" },
    ),
  );
});
