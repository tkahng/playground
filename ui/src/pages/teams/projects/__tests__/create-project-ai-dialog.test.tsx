import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/hooks/use-team", () => ({
  useTeam: () => ({ team: { id: "team-1", name: "Acme", slug: "acme" } }),
}));

vi.mock("@/lib/api", () => ({ teamAiUsageStatus: vi.fn() }));

vi.mock("@/lib/task-queries", () => ({ taskProjectCreateWithAi: vi.fn() }));

import { teamAiUsageStatus } from "@/lib/api";
import { CreateProjectAiDialog } from "../create-project-ai-dialog";

const notice =
  "AI project creation isn't available right now. You can still create a project yourself.";
const usage = { consumed: 0, limit: 10_000, remaining: 10_000 };

async function openDialog() {
  render(<CreateProjectAiDialog />);
  await userEvent.click(
    screen.getByRole("button", { name: "Create Project with AI" }),
  );
}

describe("CreateProjectAiDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("shows the form when AI is set up", async () => {
    vi.mocked(teamAiUsageStatus).mockResolvedValue({ ...usage, enabled: true });
    await openDialog();

    expect(await screen.findByRole("textbox")).toBeEnabled();
    expect(screen.getByText("Daily AI tokens")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Generate Project" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(notice)).not.toBeInTheDocument();
  });

  it("shows only a notice when AI is not set up", async () => {
    vi.mocked(teamAiUsageStatus).mockResolvedValue({ ...usage, enabled: false });
    await openDialog();

    expect(await screen.findByText(notice)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByText("Daily AI tokens")).not.toBeInTheDocument();
    expect(screen.queryByText(/try one of these/i)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Generate Project" }),
    ).not.toBeInTheDocument();
  });

  it("doesn't show the form before it knows whether AI is set up", async () => {
    vi.mocked(teamAiUsageStatus).mockReturnValue(new Promise(() => {}));
    await openDialog();

    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("shows the form when the usage can't be loaded", async () => {
    vi.mocked(teamAiUsageStatus).mockRejectedValue(new Error("no connection"));
    await openDialog();

    expect(await screen.findByRole("textbox")).toBeEnabled();
    expect(screen.queryByText(notice)).not.toBeInTheDocument();
  });
});
