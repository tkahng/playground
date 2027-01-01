import { PlayerContext } from "@/context/player-context";
import { rpsGameQueries } from "@/lib/rps-game-queries";
import type { Participant, Player } from "@/schema.types";
import { render, screen } from "@/test/test-utils";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SelectedRpsGameDialog } from "../selected-game-dialog";

// A player's ID is never the same as their user's ID. The signed-in user here is "user-1".
const host = { id: "player-host", display_name: "Hosty" } as Player;
const guest = { id: "player-guest", display_name: "Guesty" } as Player;

// Opens a game in which the host has chosen rock, and shows it to one of its two players.
function openGame(
  viewer: Player,
  game: { status: "pending" | "completed"; guest: Partial<Participant> },
) {
  vi.spyOn(rpsGameQueries, "getRpsGame").mockResolvedValue({
    data: {
      rps_game: {
        id: "game-1",
        status: game.status,
        expires_at: new Date(Date.now() + 3_600_000).toISOString(),
      },
      requesting_participant: {
        player_id: host.id,
        player: host,
        status: "completed",
        move: "rock",
        result: "lose",
      },
      invited_participant: { player_id: guest.id, player: guest, ...game.guest },
    },
  } as Awaited<ReturnType<typeof rpsGameQueries.getRpsGame>>);

  render(
    <PlayerContext.Provider value={{ player: viewer, setPlayer: () => {} }}>
      <SelectedRpsGameDialog
        dialogProps={{ open: true, onOpenChange: () => {} }}
        onClose={() => {}}
        gameId="game-1"
      />
    </PlayerContext.Provider>,
  );
}

beforeEach(() => {
  vi.spyOn(rpsGameQueries, "getLedgerBalance").mockResolvedValue({
    available_balance: 0,
  } as Awaited<ReturnType<typeof rpsGameQueries.getLedgerBalance>>);
});
afterEach(() => vi.restoreAllMocks());

// Without this, a challenge can't be answered: the dialog takes the guest for the host.
it("lets the challenged player choose a move", async () => {
  openGame(guest, { status: "pending", guest: { status: "pending" } });

  expect(await screen.findByText("Choose Your Move")).toBeInTheDocument();
  expect(screen.getByText(/your game against hosty/i)).toBeInTheDocument();
});

// The host has already chosen, so they only wait for the other player.
it("tells the host who they are waiting for", async () => {
  openGame(host, { status: "pending", guest: { status: "pending" } });

  expect(await screen.findByText("Waiting for Guesty")).toBeInTheDocument();
  expect(screen.queryByText("Choose Your Move")).not.toBeInTheDocument();
});

// The guest's paper beat the host's rock, so the guest must not see the host's defeat.
it("shows the challenged player their own result", async () => {
  openGame(guest, {
    status: "completed",
    guest: { status: "completed", move: "paper", result: "win" },
  });

  expect(await screen.findByText("You won this round")).toBeInTheDocument();
});
