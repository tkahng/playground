import { AuthContext } from "@/context/auth-context";
import { mockAuthContext, render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import SignupPage from "../signup";

beforeEach(() => {
  vi.clearAllMocks();
});

/** Fills in the sign-up form as a visitor and sends it. */
async function signUp(password: string) {
  const user = userEvent.setup();
  render(
    <AuthContext.Provider value={{ ...mockAuthContext, user: null }}>
      <SignupPage />
    </AuthContext.Provider>,
  );
  await user.type(await screen.findByLabelText("Full Name"), "Test");
  await user.type(screen.getByLabelText("Email"), "new@example.com");
  await user.type(screen.getByLabelText("Password"), password);
  await user.click(screen.getByRole("button", { name: "Create account" }));
}

// The form has the same minimum as the API. Without it, people would only see the API's
// "validation failed", which doesn't say what to change.
it("doesn't send a password of 7 characters", async () => {
  await signUp("1234567");

  expect(screen.getByLabelText("Password")).toBeInvalid();
  expect(mockAuthContext.signUp).not.toHaveBeenCalled();
});

it("sends a password of 8 characters", async () => {
  await signUp("12345678");

  await waitFor(() =>
    expect(mockAuthContext.signUp).toHaveBeenCalledWith({
      name: "Test",
      email: "new@example.com",
      password: "12345678",
    }),
  );
});
