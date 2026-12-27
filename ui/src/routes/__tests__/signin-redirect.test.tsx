import { Providers } from "@/components/providers";
import { client } from "@/lib/client";
import { routeTree } from "@/routeTree.gen";
import { mockUserTokens } from "@/test/test-utils";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { cleanup, render, waitFor } from "@testing-library/react";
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

async function open(path: string, target = "/signin") {
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
  });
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
