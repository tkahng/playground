import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, beforeEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({ confirmVerificationOtp: vi.fn() }));

import { confirmVerificationOtp } from "@/lib/api";
import VerifyEmailPage from "../verify-email";

beforeAll(() => {
  // The code input needs these, and jsdom doesn't have them.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  document.elementFromPoint = () => null;
});

beforeEach(() => vi.clearAllMocks());

it("shows an error for a code that is too short", async () => {
  const user = userEvent.setup();
  render(<VerifyEmailPage />);

  await user.type(screen.getByLabelText("Verification code"), "123");
  await user.click(screen.getByRole("button", { name: "Verify" }));

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "The code must be 6 digits",
  );
  expect(confirmVerificationOtp).not.toHaveBeenCalled();
});

// The code has only digits. A letter is a typing mistake, and must not take the place of a digit.
it("ignores letters in the code", async () => {
  const user = userEvent.setup();
  render(<VerifyEmailPage />);
  const code = screen.getByLabelText("Verification code");

  await user.type(code, "1a2b3");

  expect(code).toHaveValue("123");
});

// Most people paste the code, and copying it from an email often takes spaces along.
it.each(["123456", " 123456 ", "123 456"])(
  "sends the pasted code %j",
  async (copied) => {
    const user = userEvent.setup();
    render(<VerifyEmailPage />);

    await user.click(screen.getByLabelText("Verification code"));
    await user.paste(copied);

    // A complete code is sent without a click on Verify.
    await waitFor(() =>
      expect(confirmVerificationOtp).toHaveBeenCalledExactlyOnceWith(
        "test-access-token",
        "123456",
      ),
    );
  },
);
