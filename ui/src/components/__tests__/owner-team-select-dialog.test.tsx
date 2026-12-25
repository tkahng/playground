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

it("finds a team by its name, not by its ID", async () => {
  vi.mocked(getUserTeamMembers).mockResolvedValue({
    data: [
      {
        // Contains a, c and e in that order, which is enough for a match.
        id: "01a2aba6-2f73-7c64-8e34-547d7cf7ccd3",
        team: { id: "team-1", name: "Globex", slug: "globex" },
      },
      {
        id: "01921114-2073-7764-9091-911311433734",
        team: { id: "team-2", name: "Ace Labs", slug: "ace-labs" },
      },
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
  expect(await screen.findByRole("option", { name: "Globex" })).toBeVisible();
  await user.type(screen.getByPlaceholderText("Search teams..."), "ace");

  expect(await screen.findByRole("option", { name: "Ace Labs" })).toBeVisible();
  expect(
    screen.queryByRole("option", { name: "Globex" }),
  ).not.toBeInTheDocument();
});
