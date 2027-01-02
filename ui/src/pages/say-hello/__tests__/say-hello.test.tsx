import { ApiError } from "@/lib/error";
import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

// The position that the browser reports. No device is there, because latitude ends at 90.
vi.mock("@uidotdev/usehooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@uidotdev/usehooks")>()),
  useGeolocation: () => ({ loading: false, latitude: 999, longitude: 10 }),
}));
// The button's animation and the live stream need these, which the test environment doesn't have.
vi.stubGlobal(
  "IntersectionObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);
vi.mock("@react-nano/use-event-source", () => ({
  useEventSource: () => [null],
  useEventSourceListener: () => {},
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => vi.fn(),
}));
vi.mock("@/lib/user-reaction-queries", () => ({
  userReactionQueries: { createReaction: vi.fn(), getStats: vi.fn() },
}));
vi.mock("sonner", () => ({
  toast: Object.assign(vi.fn(), { success: vi.fn(), error: vi.fn() }),
}));

import { userReactionQueries } from "@/lib/user-reaction-queries";
import { toast } from "sonner";
import SayHelloPage from "../say-hello2";

// The server refuses a position that doesn't exist. Trying again later doesn't help, so the page
// must say that the position is the problem.
it("says that the position is wrong when the server refuses it", async () => {
  vi.mocked(userReactionQueries.getStats).mockResolvedValue({
    top_five_countries: [],
    total_reactions: 0,
  });
  vi.mocked(userReactionQueries.createReaction).mockRejectedValue(
    new ApiError("validation failed", "Unprocessable Entity", 422),
  );

  render(<SayHelloPage />);
  await userEvent.click(
    await screen.findByRole("button", { name: "Say Hello" }),
  );

  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledExactlyOnceWith(
      "We are having trouble locating you",
      { description: "Your device sent a position that doesn't exist." },
    ),
  );
  expect(toast.success).not.toHaveBeenCalled();
});

// Saying hello is the only thing to do on this page, so it must work without a mouse.
it.each(["{Enter}", " "])("says hello with the keyboard (%j)", async (key) => {
  vi.mocked(userReactionQueries.getStats).mockResolvedValue({
    top_five_countries: [],
    total_reactions: 0,
  });
  vi.mocked(userReactionQueries.createReaction)
    .mockReset()
    .mockResolvedValue(undefined);
  render(<SayHelloPage />);
  const button = await screen.findByRole("button", { name: "Say Hello" });

  // Tab must reach the button. A page without it ends the loop, and the check fails.
  for (let i = 0; i < 10 && document.activeElement !== button; i++) {
    await userEvent.tab();
  }
  expect(button).toHaveFocus();
  await userEvent.keyboard(key);

  await waitFor(() =>
    expect(userReactionQueries.createReaction).toHaveBeenCalledOnce(),
  );
});

// Some visitors have an address that belongs to no country. Their hello must still read well, and
// not end after "Someone from".
it.each([
  ["", "Someone said hello"],
  ["FR", "Someone from France"],
])("shows a hello from country %j as %j", async (country, text) => {
  vi.mocked(userReactionQueries.getStats).mockResolvedValue({
    top_five_countries: [],
    total_reactions: 1,
    last_created: { id: "hello-1", country, created_at: "2027-01-01T00:00:00Z" },
  });

  render(<SayHelloPage />);

  // This matches the whole text, so "Someone from" with nothing after it fails.
  expect(await screen.findByText(text)).toBeInTheDocument();
});
