import { describe, expect, it } from "vitest";
import { createMemoryHistory, createRouter } from "@tanstack/react-router";
import { routeTree } from "@/routeTree.gen";

describe("old account billing address", () => {
  it("sends the user to their teams", async () => {
    const router = createRouter({
      routeTree,
      history: createMemoryHistory({
        initialEntries: ["/account/settings/billing"],
      }),
    });
    await router.load();
    expect(router.state.location.pathname).toBe("/account/teams");
  });
});
