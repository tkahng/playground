import { ApiError } from "@/lib/error";
import { mockAuthContext, render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

// Stable objects: the page resets its form whenever the user's data changes.
const { me, navigate } = vi.hoisted(() => ({
  me: {
    data: {
      name: "Test",
      email: "test@example.com",
      accounts: [{ provider: "credentials" }],
    },
  },
  navigate: vi.fn(),
}));
vi.mock("@/lib/queries", () => ({ useMeQuery: () => me }));
vi.mock("@/components/dashboard-sidebar", () => ({
  DashboardSidebar: () => null,
}));
vi.mock("@/lib/api", () => ({
  deleteUser: vi.fn(),
  requestVerification: vi.fn(),
  resetPassword: vi.fn(),
  updateMe: vi.fn(),
}));
// Sends the request at once. session.test.ts tests what replaceSession does with the answer.
vi.mock("@/lib/session", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/session")>()),
  replaceSession: vi.fn((send) =>
    send("test-access-token", new AbortController().signal),
  ),
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => navigate,
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import { deleteUser, resetPassword } from "@/lib/api";
import { toast } from "sonner";
import AccountSettingsPage from "../general-settings";

beforeEach(() => {
  vi.clearAllMocks();
});

/** Opens the page and clicks Delete Account, which opens the dialog. */
async function openDeleteDialog() {
  const user = userEvent.setup();
  render(<AccountSettingsPage />);
  await user.click(
    await screen.findByRole("button", { name: "Delete Account" }),
  );
  return user;
}

// Deleting an account can't be undone, so one click must never be enough.
describe("Delete Account", () => {
  it("says what happens, and changes nothing after Cancel", async () => {
    const user = await openDeleteDialog();

    // The dialog explains the result before anything is deleted.
    // Blog posts are deleted with their author, which people may not expect.
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("any blog posts you wrote");
    expect(dialog).toHaveTextContent("removes you from your teams");
    expect(dialog).toHaveTextContent("cannot be undone");

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(deleteUser).not.toHaveBeenCalled();
    expect(mockAuthContext.logout).not.toHaveBeenCalled();
  });

  it("deletes the account after confirming, then leaves and signs out", async () => {
    const user = await openDeleteDialog();

    await user.click(await screen.findByRole("button", { name: "Delete" }));

    await waitFor(() => expect(mockAuthContext.logout).toHaveBeenCalledOnce());
    expect(deleteUser).toHaveBeenCalledExactlyOnceWith("test-access-token");
    expect(navigate).toHaveBeenCalledExactlyOnceWith({ to: "/" });

    // Signing out first would make the sign-in check send people to the sign-in page.
    expect(navigate).toHaveBeenCalledBefore(vi.mocked(mockAuthContext.logout));
  });

  // The server refuses it for a billing owner, and its message says why.
  it("shows why an account can't be deleted, and stays signed in", async () => {
    vi.mocked(deleteUser).mockRejectedValueOnce(
      new ApiError("Transfer billing first"),
    );
    const user = await openDeleteDialog();

    await user.click(await screen.findByRole("button", { name: "Delete" }));

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Transfer billing first"),
    );
    expect(mockAuthContext.logout).not.toHaveBeenCalled();
    expect(navigate).not.toHaveBeenCalled();
  });

  // Without a message from the server, the page must still name the right action.
  it("says that deleting failed if the error has no message", async () => {
    vi.mocked(deleteUser).mockRejectedValueOnce(new ApiError(""));
    const user = await openDeleteDialog();

    await user.click(await screen.findByRole("button", { name: "Delete" }));

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Failed to delete account"),
    );
  });
});

// The form has the same limits as the API, so people see the rule next to the field.
describe("Change password", () => {
  /** Fills in both passwords and saves. */
  async function changePassword(current: string, next: string) {
    const user = userEvent.setup();
    render(<AccountSettingsPage />);
    await user.type(await screen.findByLabelText("Current Password"), current);
    await user.type(screen.getByLabelText("New Password"), next);
    // The first Save button belongs to the profile form.
    await user.click(screen.getAllByRole("button", { name: "Save" })[1]!);
  }

  it("refuses a new password of 7 characters", async () => {
    await changePassword("Password123!", "1234567");

    expect(
      await screen.findByText("String must contain at least 8 character(s)"),
    ).toBeInTheDocument();
    expect(resetPassword).not.toHaveBeenCalled();
  });

  // Older accounts can have a shorter password, and must be able to replace it.
  it("accepts a short current password", async () => {
    await changePassword("short", "12345678");

    await waitFor(() =>
      expect(resetPassword).toHaveBeenCalledWith(
        "test-access-token",
        "short",
        "12345678",
        expect.any(AbortSignal),
      ),
    );
  });
});
