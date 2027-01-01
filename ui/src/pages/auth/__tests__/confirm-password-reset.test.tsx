import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  checkPasswordReset: vi.fn().mockResolvedValue(true),
  confirmPasswordReset: vi.fn(),
}));

import PublicLayout from "@/layouts/public-layout";
import ConfirmPasswordReset from "../confirm-password-reset";

// The layout around the page already has a header and a footer, so the page must not add its own.
it("shows one header and one footer", async () => {
  render(
    <PublicLayout>
      <ConfirmPasswordReset />
    </PublicLayout>,
  );

  expect(await screen.findByLabelText("New Password")).toBeInTheDocument();
  expect(screen.getAllByRole("banner")).toHaveLength(1);
  expect(screen.getAllByRole("contentinfo")).toHaveLength(1);
});
