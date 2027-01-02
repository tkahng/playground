import { Providers } from "@/components/providers";
import { client } from "@/lib/client";
import { routeTree } from "@/routeTree.gen";
import { mockUserTokens } from "@/test/test-utils";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The app signs users out when their token cannot be read or refreshed.
const signedInUser = {
  ...mockUserTokens,
  tokens: {
    ...mockUserTokens.tokens,
    access_token: `e30.${btoa(JSON.stringify({ exp: 4102444800 }))}.sig`,
  },
};

beforeEach(() => {
  vi.spyOn(client, "GET").mockRejectedValue(new Error("offline"));
  vi.spyOn(client, "POST").mockResolvedValue({ data: signedInUser } as never);
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
  }));
});

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

/** The router of the page that was opened last. */
let lastRouter: { state: { location: { pathname: string; search: unknown } } };

async function open(path: string, target = "/signin") {
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
  });
  lastRouter = router;
  let moves = 0;
  router.history.subscribe(() => {
    // Stops a redirect loop, which would otherwise hang the test.
    if (++moves > 10) throw new Error("redirect loop");
  });
  render(
    <Providers>
      <RouterProvider router={router} />
    </Providers>,
  );
  // The first test also loads the routes' code, which is slow on a busy machine.
  await waitFor(() => expect(router.state.status).toBe("idle"), {
    timeout: 15_000,
  });
  await waitFor(() => expect(router.state.location.pathname).toBe(target));
  return router.state.location.search;
}

// Someone can return from Stripe as another account, if they switched in another tab meanwhile.
it("lets someone switch to the account that paid", { timeout: 20_000 }, async () => {
  localStorage.setItem("currentUser", JSON.stringify(signedInUser));
  const page = "/payment/success?sessionId=cs_1";
  vi.spyOn(client, "GET").mockResolvedValue({
    error: { status: 403, detail: "refused" },
  } as never);
  await open(page, "/payment/success");

  // The page says who is signed in, and doesn't suggest that the payment failed.
  await screen.findByText("This payment belongs to another account");
  expect(screen.getByText(/signed in as/)).toHaveTextContent(
    signedInUser.user.email,
  );
  expect(screen.queryByText(/^Error/)).toBeNull();

  // Switching signs out and asks for the other account, and then returns to this payment.
  fireEvent.click(screen.getByRole("button", { name: "Switch account" }));
  await waitFor(() =>
    expect(lastRouter.state.location).toMatchObject({
      pathname: "/signin",
      search: { redirect_to: page },
    }),
  );
  expect(localStorage.getItem("currentUser")).toBeNull();
});

it("still shows other payment errors", { timeout: 20_000 }, async () => {
  localStorage.setItem("currentUser", JSON.stringify(signedInUser));
  vi.spyOn(client, "GET").mockResolvedValue({
    error: { status: 404, detail: "subscription not found" },
  } as never);
  await open("/payment/success?sessionId=cs_1", "/payment/success");

  // The page tries three more times first, which takes seven seconds.
  await screen.findByText("Error: subscription not found", {}, { timeout: 12_000 });
  expect(screen.queryByText(/another account/)).toBeNull();
});

describe("redirect to sign in", { timeout: 20_000 }, () => {
  it("keeps the page a signed-out user asked for", async () => {
    expect(await open("/account/friends?tab=a")).toEqual({
      redirect_to: "/account/friends?tab=a",
    });
  });

  it("keeps the admin page a user without access asked for", async () => {
    localStorage.setItem("currentUser", JSON.stringify(signedInUser));
    expect(await open("/admin/users")).toEqual({
      redirect_to: "/admin/users",
    });
    // Still signed in, so the admin layout did the redirect.
    expect(localStorage.getItem("currentUser")).not.toBe("null");
    expect(localStorage.getItem("currentUser")).not.toBeNull();
  });

  it("sends a signed-out person from an invitation to sign up", async () => {
    vi.spyOn(client, "GET").mockResolvedValue({
      data: { email: "new@example.com", team: { name: "A", slug: "a" } },
    } as never);
    expect(await open("/team-invitation?token=abc", "/signup")).toEqual({
      redirect_to: "/team-invitation?token=abc",
      email: "new@example.com",
    });
  });
});

// Sign-up doesn't sign in, so the page someone came for has to survive three steps: sign up, sign
// in and enter the code. Here that page is a team invitation, which needs a verified email.
describe("from sign-up back to the invitation", { timeout: 20_000 }, () => {
  const invitation = "/team-invitation?token=abc";

  /** Signs up from the invitation, and then signs in from the page that follows. */
  async function signUpAndSignIn() {
    await open(
      `/signup?${new URLSearchParams({ redirect_to: invitation, email: "new@example.com" })}`,
      "/signup",
    );
    fireEvent.change(screen.getByLabelText("Full Name"), { target: { value: "New" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "Password123!" } });
    fireEvent.click(screen.getByRole("button", { name: "Create account" }));

    // The same page for everyone. Nobody is signed in yet.
    await screen.findByText("Check your email to continue");
    expect(screen.getByText(/We sent an email to new@example.com/)).toBeInTheDocument();
    expect(localStorage.getItem("currentUser")).toBeNull();

    fireEvent.click(screen.getByRole("link", { name: "Sign in" }));
    fireEvent.change(await screen.findByLabelText("Password"), { target: { value: "Password123!" } });
    fireEvent.click(screen.getByRole("button", { name: "Login" }));
  }

  beforeEach(() => {
    vi.spyOn(client, "GET").mockResolvedValue({
      data: { email: "new@example.com", team: { name: "A", slug: "a" } },
    } as never);
  });

  it("asks a new user for the code, and keeps the invitation", async () => {
    await signUpAndSignIn();

    await waitFor(() =>
      expect(lastRouter.state.location).toMatchObject({
        pathname: "/verify-email",
        search: { redirect_to: invitation },
      }),
    );
  });

  // They used the link in the email, or had an account already.
  it("takes someone with a verified email straight to the invitation", async () => {
    vi.spyOn(client, "POST").mockResolvedValue({
      data: {
        ...signedInUser,
        user: { ...signedInUser.user, email_verified_at: "2024-01-01T00:00:00Z" },
      },
    } as never);
    await signUpAndSignIn();

    await waitFor(() =>
      expect(lastRouter.state.location).toMatchObject({
        pathname: "/team-invitation",
        search: { token: "abc" },
      }),
    );
  });
});
