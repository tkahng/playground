import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  adminResetUserPassword: vi.fn(),
  createUser: vi.fn(),
  getUserInfo: vi.fn().mockResolvedValue({
    email: "user@example.com",
    accounts: [{ provider: "credentials" }],
  }),
  removeUserPermission: vi.fn(),
  removeUserRole: vi.fn(),
  updateUser: vi.fn(),
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useParams: () => ({ userId: "user-2" }),
}));
// Dialogs of the other two tabs, which load data that this test doesn't need.
vi.mock("../user-permissions-dialog", () => ({
  UserPermissionDialog: () => null,
}));
vi.mock("../user-roles-dialog", () => ({ UserRolesDialog: () => null }));

import { adminResetUserPassword, createUser } from "@/lib/api";
import { CreateUserDialog } from "../create-user-dialog";
import UserEdit from "../user-edit";

const TOO_SHORT = "String must contain at least 8 character(s)";

beforeEach(() => {
  vi.mocked(adminResetUserPassword).mockClear();
  vi.mocked(createUser).mockClear();
});

// The admin forms have the same minimum as the API, so admins see the rule next to the field.
describe("Password length in the admin forms", () => {
  it("applies when an admin sets a user's password", async () => {
    const user = userEvent.setup();
    render(<UserEdit />);
    const password = await screen.findByLabelText("New Password");
    // The first Save button belongs to the profile form.
    const save = screen.getAllByRole("button", { name: "Save" })[1]!;

    await user.type(password, "1234567");
    await user.click(save);
    expect(await screen.findByText(TOO_SHORT)).toBeInTheDocument();
    expect(adminResetUserPassword).not.toHaveBeenCalled();

    // One more character is enough.
    await user.type(password, "8");
    await user.click(save);
    await waitFor(() =>
      expect(adminResetUserPassword).toHaveBeenCalledWith(
        "test-access-token",
        "user-2",
        "12345678",
      ),
    );
  });

  it("applies when an admin creates a user", async () => {
    const user = userEvent.setup();
    render(<CreateUserDialog />);
    await user.click(
      await screen.findByRole("button", { name: "Create Users" }),
    );
    await user.type(await screen.findByLabelText("Email"), "new@example.com");
    const password = screen.getByLabelText("Password");

    await user.type(password, "1234567{Enter}");
    expect(await screen.findByText(TOO_SHORT)).toBeInTheDocument();
    expect(createUser).not.toHaveBeenCalled();

    // One more character is enough.
    await user.type(password, "8{Enter}");
    await waitFor(() => expect(createUser).toHaveBeenCalledOnce());
  });
});
