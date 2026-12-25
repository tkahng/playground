import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeAll, expect, it, vi } from "vitest";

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
