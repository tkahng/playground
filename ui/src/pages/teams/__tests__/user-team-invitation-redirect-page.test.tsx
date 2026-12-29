import { AuthContext } from "@/context/auth-context";
import { client } from "@/lib/client";
import { mockAuthContext } from "@/test/test-utils";
import {
  type DefaultOptions,
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import UserTeamInvitationRedirectPage from "../user-team-invitation-redirect-page";

const invitation = {
  email: "test@example.com",
  team: { id: "team-1", name: "Acme", slug: "acme" },
  inviter_member: { user: { email: "ada@example.com" } },
};
const loaded = () => Promise.resolve({ data: invitation });
/** The server answers with an error. */
const refused = (status: number, detail: string) => () =>
  Promise.resolve({ error: { title: "Error", status, detail } });
/** The request gets no answer at all. */
const offline = () => Promise.reject(new TypeError("Failed to fetch"));

const get = vi.spyOn(client, "GET");
const post = vi.spyOn(client, "POST");

/** Opens the page as in the app, where failed loads are repeated, but without the waiting. */
function open(path: string, queries: DefaultOptions["queries"] = { retryDelay: 0 }) {
  const root = createRootRoute({ component: Outlet });
  const page = createRoute({
    getParentRoute: () => root,
    path: "/team-invitation",
    component: UserTeamInvitationRedirectPage,
  });
  // The page that opens after accepting. It never finishes loading, so tests can see what the
  // user sees on the way there.
  const dashboard = createRoute({
    getParentRoute: () => root,
    path: "/teams/$teamSlug/dashboard",
    loader: () => new Promise(() => {}),
  });
  const router = createRouter({
    routeTree: root.addChildren([page, dashboard]),
    history: createMemoryHistory({ initialEntries: [path] }),
  });
  const queryClient = new QueryClient({ defaultOptions: { queries } });
  render(
    <QueryClientProvider client={queryClient}>
      <AuthContext.Provider value={mockAuthContext}>
        <RouterProvider router={router as never} />
      </AuthContext.Provider>
    </QueryClientProvider>,
  );
  return router;
}

beforeEach(() => {
  get.mockReset();
  post.mockReset();
  vi.stubGlobal("scrollTo", () => {});
});

afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

// Repeating a request takes about 8 seconds in the app. That only makes sense if the answer can
// change, and an invitation that is unknown or expired stays so.
describe("a link that doesn't work", () => {
  it.each([
    [404, "invitation not found"],
    [410, "invitation is expired"],
  ])("shows the error after the first %i", async (status, detail) => {
    get.mockImplementation(refused(status, detail) as never);
    open("/team-invitation?token=unknown");

    expect(await screen.findByText(`Error: ${detail}`)).toBeInTheDocument();
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("shows the error right away if the token is missing", async () => {
    // With the app's own waiting time: repeating anything would take longer than this test waits.
    open("/team-invitation", {});

    expect(await screen.findByText("Error: Missing token")).toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
  });
});

// These failures can pass, so one of them must not cost the user their invitation.
describe("a failure that can pass", () => {
  it.each([
    ["a lost connection", offline],
    ["a server error", refused(500, "Something went wrong")],
    ["a request that took too long", refused(408, "timeout")],
    ["too many requests", refused(429, "too many requests")],
  ])("tries again after %s", async (_, fail) => {
    get.mockImplementationOnce(fail as never);
    get.mockImplementation(loaded as never);
    open("/team-invitation?token=abc");

    expect(await screen.findByText(/join the team: Acme/)).toBeInTheDocument();
    expect(get).toHaveBeenCalledTimes(2);
  });

  // The browser knows that it is offline, so the request waits. That is not an error yet.
  it("waits while the browser is offline", async () => {
    get.mockImplementation(loaded as never);
    onlineManager.setOnline(false);
    open("/team-invitation?token=abc");
    expect(await screen.findByText("Loading...")).toBeInTheDocument();

    // Back online, the invitation loads.
    onlineManager.setOnline(true);
    expect(await screen.findByText(/join the team: Acme/)).toBeInTheDocument();
  });

  it("shows the error when trying again doesn't help", async () => {
    get.mockImplementation(refused(500, "Something went wrong") as never);
    open("/team-invitation?token=abc");

    expect(
      await screen.findByText("Error: Something went wrong"),
    ).toBeInTheDocument();
    // The first request and three more, as for every other page.
    expect(get).toHaveBeenCalledTimes(4);
  });
});

// Two answers to one invitation contradict each other, and the second one fails.
describe("answering the invitation", () => {
  it.each(["Accept", "Decline"])(
    "blocks both buttons after %s, until it fails",
    async (name) => {
      const showError = vi.spyOn(toast, "error");
      get.mockImplementation(loaded as never);
      // The server has not answered yet.
      let fail!: () => void;
      post.mockReturnValue(
        new Promise((resolve) => {
          fail = () => resolve({ error: { status: 500, detail: "Not saved" } });
        }) as never,
      );
      const user = userEvent.setup();
      open("/team-invitation?token=abc");
      await user.click(await screen.findByRole("button", { name }));

      // Neither button can be used while the request is open.
      const accept = screen.getByRole("button", { name: "Accept" });
      const decline = screen.getByRole("button", { name: "Decline" });
      await waitFor(() => expect(accept).toBeDisabled());
      expect(decline).toBeDisabled();

      // After the failure, the user sees why and can try again.
      fail();
      await waitFor(() => expect(accept).toBeEnabled());
      expect(decline).toBeEnabled();
      expect(showError).toHaveBeenCalledWith(
        expect.stringContaining("Not saved"),
      );
    },
  );

  // The invitation page stays on screen until the next page has loaded. The address has no token
  // by then, which is not an error.
  it("shows no error on the way to the team after accepting", async () => {
    get.mockImplementation(loaded as never);
    post.mockResolvedValue({} as never);
    const user = userEvent.setup();
    const router = open("/team-invitation?token=abc");
    await user.click(await screen.findByRole("button", { name: "Accept" }));

    await waitFor(() =>
      expect(router.state.location.pathname).toBe("/teams/acme/dashboard"),
    );
    expect(screen.queryByText(/Error/)).not.toBeInTheDocument();
  });
});
