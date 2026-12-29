import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({ requestPasswordReset: vi.fn() }));

import { requestPasswordReset } from "@/lib/api";
import ResetPasswordRequestPage from "../reset-password";

beforeEach(() => {
  vi.clearAllMocks();
});

/** Opens the page, enters the address and sends the form. */
async function requestLink(email: string) {
  const user = userEvent.setup();
  render(<ResetPasswordRequestPage />);
  await user.type(screen.getByLabelText("Email"), email);
  await user.click(screen.getByRole("button", { name: "Send Reset Link" }));
  return user;
}

// The server gives the same answer for every address, so the page can't promise an email.
it("says that an email is sent only if the address has an account", async () => {
  vi.mocked(requestPasswordReset).mockResolvedValue(true);

  await requestLink("name@example.com");

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "If name@example.com has an account with a password, we sent it a link",
  );
  expect(requestPasswordReset).toHaveBeenCalledWith("name@example.com");
});

// Someone who mistyped the address sees the same message, and must be able to correct it.
it("lets the person correct the address and send again", async () => {
  vi.mocked(requestPasswordReset).mockResolvedValue(true);
  const user = await requestLink("nme@example.com");

  await user.click(await screen.findByRole("button", { name: "try again" }));
  await user.clear(screen.getByLabelText("Email"));
  await user.type(screen.getByLabelText("Email"), "name@example.com");
  await user.click(screen.getByRole("button", { name: "Send Reset Link" }));

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "If name@example.com has an account",
  );
});

// A real failure must not look like a sent email, and the person can send the form again.
it("shows an error when the request fails", async () => {
  vi.mocked(requestPasswordReset).mockRejectedValue(new Error("failed"));

  const user = await requestLink("name@example.com");

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Failed to send reset email",
  );
  await user.click(screen.getByRole("button", { name: "Try Again" }));
  expect(screen.getByRole("button", { name: "Send Reset Link" })).toBeEnabled();
});
