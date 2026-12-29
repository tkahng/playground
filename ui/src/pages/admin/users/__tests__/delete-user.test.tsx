import { ApiError } from "@/lib/error";
import { mockUserTokens, render } from "@/test/test-utils";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { navigate, route } = vi.hoisted(() => ({
  navigate: vi.fn(),
  route: { userId: "user-2" },
}));
vi.mock("@/lib/api", () => ({
  adminDeleteUser: vi.fn(),
  getUserInfo: vi.fn(),
  userPaginate: vi.fn(),
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
  useParams: () => route,
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
// Parts that load data these tests don't need.
vi.mock("../user-permissions-dialog", () => ({
  UserPermissionDialog: () => null,
}));
vi.mock("../user-roles-dialog", () => ({ UserRolesDialog: () => null }));

import { adminDeleteUser, getUserInfo, userPaginate } from "@/lib/api";
import { toast } from "sonner";
import UserEdit from "../user-edit";
import UserListPage from "../user-list";

const EMAIL = "user@example.com";

beforeEach(() => {
  vi.clearAllMocks();
  route.userId = "user-2";
  vi.mocked(getUserInfo).mockResolvedValue({
    id: "user-2",
    email: EMAIL,
  } as Awaited<ReturnType<typeof getUserInfo>>);
});

/** Clicks Delete Account on the open user page, which opens the dialog. */
async function openDeleteDialog() {
  const user = userEvent.setup();
  await user.click(
    await screen.findByRole("button", { name: "Delete Account" }),
  );
  return { user, dialog: await screen.findByRole("dialog") };
}

// Deleting a user can't be undone, so an admin must see who it is and confirm it.
describe("Delete a user as an admin", () => {
  it("says who and what is deleted, and changes nothing after Cancel", async () => {
    render(<UserEdit />);
    const { user, dialog } = await openDeleteDialog();

    // Blog posts are deleted with their author, which an admin may not expect.
    expect(dialog).toHaveTextContent(EMAIL);
    expect(dialog).toHaveTextContent("blog posts");
    expect(dialog).toHaveTextContent("cannot be undone");

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(adminDeleteUser).not.toHaveBeenCalled();
    expect(navigate).not.toHaveBeenCalled();
  });

  it("deletes the user after confirming, and the list no longer shows them", async () => {
    // Keeps loaded data like the app does. The default test client forgets it at once.
    const queryClient = new QueryClient();
    const show = (page: React.ReactNode) => (
      <QueryClientProvider client={queryClient}>{page}</QueryClientProvider>
    );

    // The admin comes from the list, so the browser still has the old one.
    vi.mocked(userPaginate).mockResolvedValueOnce({
      data: [{ id: "user-2", email: EMAIL }],
      meta: { total: 1 },
    } as Awaited<ReturnType<typeof userPaginate>>);
    const { rerender } = render(show(<UserListPage />));
    await screen.findByText(EMAIL);
    rerender(show(<UserEdit />));

    const { user } = await openDeleteDialog();
    await user.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledExactlyOnceWith({ to: "/admin/users" }),
    );
    expect(adminDeleteUser).toHaveBeenCalledExactlyOnceWith(
      "test-access-token",
      "user-2",
    );

    // Back on the list, before the new one has loaded: the old one must not show.
    vi.mocked(userPaginate).mockReturnValueOnce(new Promise(() => {}));
    rerender(show(<UserListPage />));
    expect(screen.queryByText(EMAIL)).not.toBeInTheDocument();
    expect(userPaginate).toHaveBeenCalledTimes(2);
  });

  // The server refuses it for someone who manages a team's billing, and says why.
  it("shows why a user can't be deleted, and stays on the page", async () => {
    vi.mocked(adminDeleteUser).mockRejectedValueOnce(
      new ApiError("This person manages billing for Acme"),
    );
    render(<UserEdit />);
    const { user } = await openDeleteDialog();

    await user.click(screen.getByRole("button", { name: "Delete" }));

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "This person manages billing for Acme",
      ),
    );
    expect(navigate).not.toHaveBeenCalled();
  });

  // Account settings also signs out afterwards. This page doesn't, so it sends admins there.
  it("points admins to account settings for their own account", async () => {
    route.userId = mockUserTokens.user.id;
    render(<UserEdit />);

    expect(
      await screen.findByRole("link", { name: "account settings" }),
    ).toHaveAttribute("href", "/account/settings");
    expect(
      screen.queryByRole("button", { name: "Delete Account" }),
    ).not.toBeInTheDocument();
  });
});
