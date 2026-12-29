import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { render } from "@/test/test-utils";

vi.mock("@/lib/team-queries", async (original) => ({
  ...(await original<object>()),
  getUserTeamInvitations: vi.fn(),
}));

import { getUserTeamInvitations } from "@/lib/team-queries";
import InvitationsPage from "../invitations";

// A user with more than one page of invitations must be able to reach them all.
// Each page is loaded separately, so the list may not reuse the first page's rows.
it("shows the invitations of the next page", async () => {
  // Two pages with one invitation each, named after the page.
  vi.mocked(getUserTeamInvitations).mockImplementation(
    async (_token, page) =>
      ({
        data: [{ id: `${page}`, token: "t", team: { name: `Team on page ${page}` } }],
        meta: { total: 11 },
      }) as unknown as Awaited<ReturnType<typeof getUserTeamInvitations>>,
  );
  render(<InvitationsPage />);
  await screen.findByText("Team on page 0");

  fireEvent.click(screen.getByRole("button", { name: /next/i }));

  expect(await screen.findByText("Team on page 1")).toBeInTheDocument();
});
