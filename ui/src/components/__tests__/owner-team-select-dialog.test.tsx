import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, expect, it, vi } from "vitest";

vi.mock("@/lib/team-queries", () => ({ getUserTeamMembers: vi.fn() }));

import { getUserTeamMembers } from "@/lib/team-queries";
import { OwnerTeamSelectDialog } from "../pricing/owner-team-select-dialog";

beforeAll(() => {
  // The team list needs these, and jsdom doesn't have them.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = () => {};
});

it("finds a team by part of its name", async () => {
  vi.mocked(getUserTeamMembers).mockResolvedValue({
    data: [
      { id: "member-1", team: { id: "team-1", name: "Acme", slug: "acme" } },
      { id: "member-2", team: { id: "team-2", name: "Globex", slug: "globex" } },
    ],
    meta: { total: 2 },
  } as never);
  const user = userEvent.setup();
  render(
    <OwnerTeamSelectDialog>
      <button>Subscribe</button>
    </OwnerTeamSelectDialog>,
  );

  await user.click(await screen.findByRole("button", { name: "Subscribe" }));
  await user.click(await screen.findByRole("combobox"));
  expect(await screen.findByRole("option", { name: "Acme" })).toBeVisible();
  await user.type(screen.getByPlaceholderText("Search teams..."), "glob");

  expect(await screen.findByRole("option", { name: "Globex" })).toBeVisible();
  expect(
    screen.queryByRole("option", { name: "Acme" }),
  ).not.toBeInTheDocument();
});
