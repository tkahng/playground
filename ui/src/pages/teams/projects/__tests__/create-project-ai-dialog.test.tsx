import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/hooks/use-team", () => ({
  useTeam: () => ({ team: { id: "team-1", name: "Acme", slug: "acme" } }),
}));

vi.mock("@/lib/api", () => ({ teamAiUsageStatus: vi.fn() }));

vi.mock("@/lib/task-queries", () => ({ taskProjectCreateWithAi: vi.fn() }));

import { teamAiUsageStatus } from "@/lib/api";
import { ApiError } from "@/lib/error";
import { taskProjectCreateWithAi } from "@/lib/task-queries";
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

type Usage = Awaited<ReturnType<typeof teamAiUsageStatus>>;

/** Keeps the usage request waiting until the returned function is called. */
function delayedUsage() {
  let answer!: (usage: Usage) => void;
  vi.mocked(teamAiUsageStatus).mockReturnValue(
    new Promise<Usage>((resolve) => {
      answer = resolve;
    }),
  );
  return answer;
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

  it("keeps what is typed while the usage loads", async () => {
    const answer = delayedUsage();
    await openDialog();
    await userEvent.keyboard("My first plan");
    expect(screen.queryByText("Daily AI tokens")).not.toBeInTheDocument();

    answer({ ...usage, enabled: true });
    expect(await screen.findByText("Daily AI tokens")).toBeInTheDocument();
    expect(screen.getByRole("textbox")).toHaveValue("My first plan");
    expect(screen.getByRole("textbox")).toHaveFocus();
  });

  it("keeps focus in the dialog when the notice replaces the form", async () => {
    const answer = delayedUsage();
    await openDialog();
    await userEvent.keyboard("My first plan");

    answer({ ...usage, enabled: false });
    expect(await screen.findByText(notice)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("dialog")).toHaveFocus());

    await userEvent.tab();
    expect(screen.getByRole("button", { name: "Close" })).toHaveFocus();
    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
  });

  it("shows the form when the usage can't be loaded", async () => {
    vi.mocked(teamAiUsageStatus).mockRejectedValue(new Error("no connection"));
    await openDialog();

    expect(await screen.findByRole("textbox")).toBeEnabled();
    expect(screen.queryByText(notice)).not.toBeInTheDocument();
  });

  it("focuses the prompt when it opens, and on reopening", async () => {
    vi.mocked(teamAiUsageStatus).mockResolvedValue({ ...usage, enabled: true });
    await openDialog();
    expect(await screen.findByRole("textbox")).toHaveFocus();

    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Create Project with AI" }),
    );
    expect(await screen.findByRole("textbox")).toHaveFocus();
  });

  it("has only the Close button to focus when AI is not set up", async () => {
    vi.mocked(teamAiUsageStatus).mockResolvedValue({ ...usage, enabled: false });
    await openDialog();
    await screen.findByText(notice);

    const close = screen.getByRole("button", { name: "Close" });
    await userEvent.tab();
    expect(close).toHaveFocus();
    await userEvent.tab();
    expect(close).toHaveFocus();
    expect(screen.getAllByRole("button")).toEqual([close]);
  });

  it.each([
    { error: new ApiError("Not available"), message: "Not available" },
    {
      error: new TypeError("Failed to fetch"),
      message: "The AI service is temporarily unavailable. Please try again.",
    },
  ])("shows '$message' once when creating fails", async ({ error, message }) => {
    vi.mocked(teamAiUsageStatus).mockResolvedValue({ ...usage, enabled: true });
    vi.mocked(taskProjectCreateWithAi).mockRejectedValue(error);
    await openDialog();
    await userEvent.type(await screen.findByRole("textbox"), "My plan");
    await userEvent.click(
      screen.getByRole("button", { name: "Generate Project" }),
    );
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(
      screen.getByRole("dialog", { name: "Something went wrong" }),
    ).toHaveAccessibleDescription(message);

    await userEvent.click(screen.getByRole("button", { name: "Edit Prompt" }));
    expect(screen.getByRole("textbox")).toHaveValue("My plan");
    expect(screen.getByRole("textbox")).toHaveFocus();
  });
});
