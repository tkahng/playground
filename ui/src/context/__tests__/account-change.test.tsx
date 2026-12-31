import { AuthProvider } from "@/context/auth-context";
import { PlayerProvider } from "@/context/player-context";
import { TeamProvider } from "@/context/team-context";
import { usePlayer } from "@/hooks/use-current-player";
import { useTeam } from "@/hooks/use-team";
import { setSession } from "@/lib/session";
import type { Player, TeamWithMember, UserInfoTokens } from "@/schema.types";
import { mockUserTokens } from "@/test/test-utils";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";

// One tab can be used by one account after another without a reload. The next account must not
// see or use what the previous one left in memory or in local storage.

/** A signed-in user whose token works for years, so that nothing is renewed. */
const signedIn = (id: string): UserInfoTokens => ({
  ...mockUserTokens,
  user: { ...mockUserTokens.user, id },
  tokens: {
    ...mockUserTokens.tokens,
    access_token: `e30.${btoa(JSON.stringify({ user_id: id, exp: 4102444800 }))}.sig`,
    refresh_token: `refresh-${id}`,
    expires_in: 3600,
  },
});
const teamOf = (userId: string) =>
  ({ name: `team of ${userId}`, member: { user_id: userId } }) as TeamWithMember;
const playerOf = (userId: string) =>
  ({ display_name: `player of ${userId}`, user_id: userId }) as Player;

let queryClient: QueryClient;

/** Shows the current team and player. The button opens those of user-1. */
function Page() {
  const { team, teamMember, setTeam } = useTeam();
  const { player, setPlayer } = usePlayer();
  const openFirst = () => {
    setTeam(teamOf("user-1"));
    setPlayer(playerOf("user-1"));
  };
  return (
    <>
      <p>
        {team?.name ?? "no team"}, {teamMember?.user_id ?? "no member"},{" "}
        {player?.display_name ?? "no player"}
      </p>
      <button onClick={openFirst}>Open</button>
    </>
  );
}

const open = () =>
  render(
    <QueryClientProvider client={queryClient}>
      <AuthProvider>
        <PlayerProvider>
          <TeamProvider>
            <Page />
          </TeamProvider>
        </PlayerProvider>
      </AuthProvider>
    </QueryClientProvider>,
  );

const EMPTY = "no team, no member, no player";
const FIRST = "team of user-1, user-1, player of user-1";

beforeEach(() => {
  queryClient = new QueryClient();
  localStorage.setItem("currentUser", JSON.stringify(signedIn("user-1")));
});

afterEach(() => {
  cleanup();
  localStorage.clear();
});

it("doesn't give the next account in this tab the previous one's data", () => {
  open();
  fireEvent.click(screen.getByText("Open"));
  expect(screen.getByText(FIRST)).toBeInTheDocument();
  queryClient.setQueryData(["current-player"], "player of user-1");

  // New tokens for the same account change nothing.
  act(() => setSession({ ...signedIn("user-1"), roles: ["basic"] }));
  expect(screen.getByText(FIRST)).toBeInTheDocument();
  expect(queryClient.getQueryData(["current-player"])).toBe("player of user-1");

  // Signing out removes the data, and it doesn't come back for someone else.
  act(() => setSession(null));
  expect(screen.getByText(EMPTY)).toBeInTheDocument();
  expect(queryClient.getQueryData(["current-player"])).toBeUndefined();
  act(() => setSession(signedIn("user-2")));
  expect(screen.getByText(EMPTY)).toBeInTheDocument();
});

// A tab of the old account can save its team again just before it reloads.
it("ignores a saved team and player of another account", () => {
  localStorage.setItem("currentTeamWithMember", JSON.stringify(teamOf("user-2")));
  localStorage.setItem("currentTeamMember", JSON.stringify(teamOf("user-2").member));
  localStorage.setItem("currentPlayer", JSON.stringify(playerOf("user-2")));
  open();
  expect(screen.getByText(EMPTY)).toBeInTheDocument();
});
