import { Providers } from "@/components/providers";
import { routeTree } from "@/routeTree.gen";
import { mockUserTokens } from "@/test/test-utils";
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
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
  vi.unstubAllGlobals();
});

async function open(path: string) {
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
  await waitFor(() => expect(router.state.status).toBe("idle"));
  await waitFor(() => expect(router.state.location.pathname).toBe("/signin"));
  return router.state.location.search;
}

describe("redirect to sign in", () => {
  it("keeps the page a signed-out user asked for", async () => {
    expect(await open("/account/friends?tab=a")).toEqual({
      redirect_to: "/account/friends?tab=a",
    });
  });

  it("keeps the admin page a user without access asked for", async () => {
    localStorage.setItem("currentUser", JSON.stringify(mockUserTokens));
    expect(await open("/admin/users")).toEqual({
      redirect_to: "/admin/users",
    });
  });
});
