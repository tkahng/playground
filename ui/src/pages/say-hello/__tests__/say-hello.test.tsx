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
  // The button is a div, and the title has the same text.
  await userEvent.click(
    await screen.findByText("Say Hello", { selector: "div" }),
  );

  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledExactlyOnceWith(
      "We are having trouble locating you",
      { description: "Your device sent a position that doesn't exist." },
    ),
  );
  expect(toast.success).not.toHaveBeenCalled();
});
