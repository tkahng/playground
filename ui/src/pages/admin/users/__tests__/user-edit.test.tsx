import { ApiError } from "@/lib/error";
import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  adminResetUserPassword: vi.fn(),
  createUserPermissions: vi.fn(),
  createUserRoles: vi.fn(),
  getUserInfo: vi.fn(),
  getUserPermissions2: vi.fn(),
  removeUserPermission: vi.fn(),
  removeUserRole: vi.fn(),
  rolesPaginate: vi.fn(),
  updateUser: vi.fn(),
}));
vi.mock("@tanstack/react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useParams: () => ({ userId: "user-2" }),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import {
  adminResetUserPassword,
  createUserPermissions,
  createUserRoles,
  getUserInfo,
  getUserPermissions2,
  removeUserPermission,
  removeUserRole,
  rolesPaginate,
  updateUser,
} from "@/lib/api";
import { toast } from "sonner";
import UserEdit from "../user-edit";

const IMAGE = "https://example.com/old.png";
const REASON = "The reason from the server";

// A user with one of everything the page can change.
const USER = {
  id: "user-2",
  email: "user@example.com",
  name: "Test",
  image: IMAGE,
  accounts: [{ provider: "credentials" }],
  roles: [{ id: "role-1", name: "editor" }],
  permissions: [
    { id: "perm-1", name: "write", is_directly_assigned: true, roles: [] },
  ],
} as unknown as Awaited<ReturnType<typeof getUserInfo>>;

// What the two dialogs offer to add.
const OPTION = { id: "0b1f5a9e-7c52-4f0e-9a51-3a1f0d6c2b11", name: "extra" };

beforeEach(() => {
  vi.resetAllMocks();

  // The dialogs need these to show their options, and jsdom has neither.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = () => {};

  vi.mocked(getUserInfo).mockResolvedValue(USER);
  vi.mocked(rolesPaginate).mockResolvedValue({
    data: [OPTION],
  } as Awaited<ReturnType<typeof rolesPaginate>>);
  vi.mocked(getUserPermissions2).mockResolvedValue({
    data: [OPTION],
  } as Awaited<ReturnType<typeof getUserPermissions2>>);
});

/**
 * Opens a tab of the page. The address keeps the open tab and all tests share it, so each test
 * must choose its own.
 */
async function openPage(tab = "Account") {
  const user = userEvent.setup();
  render(<UserEdit />);
  await user.click(await screen.findByRole("tab", { name: tab }));
  return user;
}

/** Saves the profile form. The second Save button belongs to the password form. */
async function saveProfile(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getAllByRole("button", { name: "Save" })[0]!);
}

// The API replaces the whole profile, so the form must send the image every time.
describe("The image of a user", () => {
  it("is saved when it changes", async () => {
    const user = await openPage();
    const image = screen.getByLabelText("Image");
    expect(image).toHaveValue(IMAGE);

    await user.clear(image);
    await user.type(image, "https://example.com/new.png");
    await saveProfile(user);

    await waitFor(() =>
      expect(updateUser).toHaveBeenCalledExactlyOnceWith(
        "test-access-token",
        "user-2",
        expect.objectContaining({ image: "https://example.com/new.png" }),
      ),
    );
  });

  it("stays when only the name changes", async () => {
    const user = await openPage();

    await user.type(screen.getByLabelText("Name"), " User");
    await saveProfile(user);

    await waitFor(() =>
      expect(updateUser).toHaveBeenCalledExactlyOnceWith(
        "test-access-token",
        "user-2",
        expect.objectContaining({ name: "Test User", image: IMAGE }),
      ),
    );
  });

  // The API refuses empty text as an address, so the field must be left out.
  it("is removed when the field is empty", async () => {
    const user = await openPage();

    await user.clear(screen.getByLabelText("Image"));
    await saveProfile(user);

    await waitFor(() => expect(updateUser).toHaveBeenCalledOnce());
    expect(vi.mocked(updateUser).mock.calls[0]![2].image).toBeUndefined();
  });

  // The same limit as the API, so admins see the rule next to the field.
  it("can't be longer than 200 characters", async () => {
    const user = await openPage();

    // Pasting is much faster than typing this many characters.
    await user.clear(screen.getByLabelText("Image"));
    await user.click(screen.getByLabelText("Image"));
    await user.paste(`https://example.com/${"a".repeat(181)}`);
    await saveProfile(user);

    expect(
      await screen.findByText("String must contain at most 200 character(s)"),
    ).toBeInTheDocument();
    expect(updateUser).not.toHaveBeenCalled();
  });
});

// Admins mark an email as verified with the checkbox. The page can't send the email.
it("has no button to send a verification email", async () => {
  await openPage();

  // The checkbox shows that the profile form of an unverified user is open.
  expect(screen.getByLabelText("Email Verified")).not.toBeChecked();
  expect(
    screen.queryByRole("button", { name: "Send Verification Email" }),
  ).not.toBeInTheDocument();
});

// A wrong placeholder makes admins type the wrong thing, such as the old password.
it("shows a placeholder that fits each field", async () => {
  await openPage();

  expect(screen.getByLabelText("Name")).toHaveAttribute("placeholder", "Name");
  expect(screen.getByLabelText("Image")).toHaveAttribute(
    "placeholder",
    "Image URL",
  );
  expect(screen.getByLabelText("New Password")).toHaveAttribute(
    "placeholder",
    "New Password",
  );
});

// The server says why it refuses a change, and the admin needs that to fix it.
describe("The reason for a refused change is shown", () => {
  /** Checks that the only message is the reason. */
  async function expectReason() {
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledExactlyOnceWith(REASON),
    );
    expect(toast.success).not.toHaveBeenCalled();
  }

  it("for the profile", async () => {
    vi.mocked(updateUser).mockRejectedValueOnce(new ApiError(REASON));
    const user = await openPage();

    await user.type(screen.getByLabelText("Name"), "!");
    await saveProfile(user);

    await expectReason();
  });

  it("for a new password", async () => {
    vi.mocked(adminResetUserPassword).mockRejectedValueOnce(
      new ApiError(REASON),
    );
    const user = await openPage();

    await user.type(screen.getByLabelText("New Password"), "12345678{Enter}");

    await expectReason();
  });

  /** Opens a tab, clicks the bin in its only row and confirms. */
  async function removeFromTab(tab: string) {
    const user = await openPage(tab);
    const row = (await screen.findAllByRole("row"))[1]!;
    await user.click(row.querySelector("button")!);
    await user.click(await screen.findByRole("button", { name: "Delete" }));
  }

  it("for removing a role", async () => {
    vi.mocked(removeUserRole).mockRejectedValueOnce(new ApiError(REASON));

    await removeFromTab("roles");

    await expectReason();
  });

  it("for removing a permission", async () => {
    vi.mocked(removeUserPermission).mockRejectedValueOnce(new ApiError(REASON));

    await removeFromTab("permissions");

    await expectReason();
  });

  /** Opens a tab and its dialog, picks the only option and submits. */
  async function addFromTab(tab: string, openButton: string) {
    const user = await openPage(tab);
    await user.click(await screen.findByRole("button", { name: openButton }));
    await user.click(await screen.findByRole("combobox"));
    await user.click(await screen.findByText(OPTION.name));
    // Both dialogs use this text on their submit button.
    await user.click(screen.getByRole("button", { name: "Assign roles" }));
  }

  it("for adding a role", async () => {
    vi.mocked(createUserRoles).mockRejectedValueOnce(new ApiError(REASON));

    await addFromTab("roles", "Assign Roles");

    await expectReason();
  });

  it("for adding a permission", async () => {
    vi.mocked(createUserPermissions).mockRejectedValueOnce(
      new ApiError(REASON),
    );

    await addFromTab("permissions", "Assign Permissions");

    await expectReason();
  });
});

// Without a reason from the server, the page must still name what failed.
it("says what failed if the error has no message", async () => {
  vi.mocked(updateUser).mockRejectedValueOnce(new ApiError(""));
  const user = await openPage();

  await user.type(screen.getByLabelText("Name"), "!");
  await saveProfile(user);

  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith("Failed to update user"),
  );
});

// An admin must see why a user has a permission. One that comes from a role can't be removed here.
it("shows where each permission comes from", async () => {
  const role = { id: "role-1", name: "editor" };
  vi.mocked(getUserInfo).mockResolvedValue({
    ...USER,
    permissions: [
      { id: "p-1", name: "read", is_directly_assigned: true, roles: [] },
      { id: "p-2", name: "edit", is_directly_assigned: false, roles: [role] },
      { id: "p-3", name: "both", is_directly_assigned: true, roles: [role] },
    ],
  } as unknown as typeof USER);
  await openPage("permissions");

  // The first row is the header. The last cell holds the button to remove it.
  await screen.findByText("read");
  const rows = screen.getAllByRole("row").slice(1);
  expect(rows.map((row) => row.querySelectorAll("td")[2]!.textContent)).toEqual(
    ["Direct", "Role: editor", "Direct, Role: editor"],
  );
  expect(rows.map((row) => row.querySelector("button")!.disabled)).toEqual([
    false,
    true,
    false,
  ]);
});
