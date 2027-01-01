import { AuthProvider } from "@/context/auth-context";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { signOut } from "@/lib/api";
import { mockUserTokens } from "@/test/test-utils";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

vi.mock("@/lib/api");

afterEach(() => localStorage.clear());

function Page() {
  const { user, logout } = useAuthProvider();
  return <button onClick={logout}>{user ? "Log out" : "Signed out"}</button>;
}

// Every sign-out button uses logout. session.test.ts covers what happens when this goes wrong.
it("logout ends the session on the server too", async () => {
  // Someone is signed in, with a token that works for years, so that nothing is renewed.
  const access_token = `e30.${btoa(JSON.stringify({ exp: 4102444800 }))}.sig`;
  localStorage.setItem(
    "currentUser",
    JSON.stringify({
      ...mockUserTokens,
      tokens: { ...mockUserTokens.tokens, access_token, refresh_token: "refresh-1" },
    }),
  );
  vi.mocked(signOut).mockResolvedValue();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AuthProvider>
        <Page />
      </AuthProvider>
    </QueryClientProvider>,
  );

  fireEvent.click(screen.getByText("Log out"));

  await waitFor(() => expect(signOut).toHaveBeenCalledWith("refresh-1"));
  expect(screen.getByText("Signed out")).toBeInTheDocument();
});
