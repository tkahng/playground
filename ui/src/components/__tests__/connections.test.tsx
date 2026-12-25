import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { expect, it, vi } from "vitest";
import { getAuthUrl } from "@/lib/api";
import { ApiError } from "@/lib/error";
import { render } from "@/test/test-utils";
import { ProviderConnectionForm, providerNames } from "../connections";

vi.mock("@/lib/api", () => ({ getAuthUrl: vi.fn() }));
vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

it.each([
  { providerName: providerNames[0], label: "GitHub" },
  { providerName: providerNames[1], label: "Google" },
])(
  "shows an error when $label sign-in can't start",
  async ({ providerName, label }) => {
    vi.mocked(getAuthUrl).mockRejectedValue(new ApiError("not found"));
    render(
      <ProviderConnectionForm
        type="Login"
        providerName={providerName}
        redirectTo={null}
      />,
    );
    await userEvent.click(screen.getByRole("button"));

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        `Could not continue with ${label}`,
        expect.anything(),
      ),
    );
  },
);

it.each([
  { redirectTo: "/teams/a?tab=b", want: "/teams/a?tab=b" },
  { redirectTo: encodeURIComponent("/pricing"), want: "/pricing" },
  { redirectTo: null, want: undefined },
])(
  "sends the page to return to as a full address: $redirectTo",
  async ({ redirectTo, want }) => {
    vi.mocked(getAuthUrl).mockRejectedValue(new ApiError("stop here"));
    render(
      <ProviderConnectionForm
        type="Login"
        providerName="google"
        redirectTo={redirectTo}
      />,
    );
    await userEvent.click(screen.getByRole("button"));

    expect(getAuthUrl).toHaveBeenLastCalledWith({
      provider: "google",
      redirect: want && window.location.origin + want,
      email: undefined,
    });
  },
);
