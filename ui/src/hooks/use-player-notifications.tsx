import { useAuthProvider } from "@/hooks/use-auth-provider";
import { usePlayer } from "@/hooks/use-current-player";
import { friendsQueries } from "@/lib/friends-queries";
import { useQueryClient } from "@tanstack/react-query";
import { useEventSourceListener } from "@react-nano/use-event-source";
import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";

/** How long to wait before asking for a new ticket when a connection fails. */
const RECONNECT_MS = 5_000;

export function usePlayerNotifications() {
  const { user } = useAuthProvider();
  const { player } = usePlayer();
  const queryClient = useQueryClient();

  const [activeSource, setActiveSource] = useState<EventSource | null>(null);

  const token = user?.tokens.access_token;
  const playerId = player?.id;

  useEffect(() => {
    if (!token || !playerId) return;

    let stopped = false;
    let source: EventSource | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;

    const connect = async () => {
      try {
        const { ticket } = await friendsQueries.issuePlayerSseTicket({ token });
        if (stopped) return;
        source = new EventSource(
          `/api/players/${playerId}/sse?ticket=${ticket}`,
        );
      } catch {
        if (!stopped) retry = setTimeout(connect, RECONNECT_MS);
        return;
      }
      const opened = source;
      // Events sent while there was no connection are lost, so load what they would have refreshed.
      opened.addEventListener("open", () => {
        for (const key of [
          "friend-requests",
          "rps-games",
          "find-rps-game",
          "ledger-balance",
        ]) {
          queryClient.invalidateQueries({ queryKey: [{ key }] });
        }
      });
      // The browser reconnects by itself, but gives up when the server refuses the ticket, which is
      // valid for a minute.
      opened.addEventListener("error", () => {
        if (opened.readyState === EventSource.CLOSED) {
          retry = setTimeout(connect, RECONNECT_MS);
        }
      });
      setActiveSource(opened);
    };
    connect();

    return () => {
      stopped = true;
      clearTimeout(retry);
      source?.close();
    };
  }, [token, playerId, queryClient]);

  const onFriendRequest = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: [{ key: "friend-requests" }] });
  }, [queryClient]);

  const onRpsGameEvent = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: [{ key: "rps-games" }] });
    queryClient.invalidateQueries({ queryKey: [{ key: "find-rps-game" }] });
  }, [queryClient]);

  const onRpsGameChallenged = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: [{ key: "rps-games" }] });
    queryClient.invalidateQueries({ queryKey: [{ key: "find-rps-game" }] });
    toast.info("You've been challenged to Rock Paper Scissors!");
  }, [queryClient]);

  const onRpsGameEnded = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: [{ key: "rps-games" }] });
    queryClient.invalidateQueries({ queryKey: [{ key: "find-rps-game" }] });
    queryClient.invalidateQueries({ queryKey: [{ key: "ledger-balance" }] });
  }, [queryClient]);

  useEventSourceListener(
    activeSource,
    ["friend_request"],
    onFriendRequest,
    [onFriendRequest]
  );

  useEventSourceListener(
    activeSource,
    ["rps_game_challenged"],
    onRpsGameChallenged,
    [onRpsGameChallenged]
  );

  useEventSourceListener(
    activeSource,
    [
      "rps_rematch_requested",
      "rps_rematch_accepted",
      "rps_rematch_declined",
      "rps_rematch_expired",
    ],
    onRpsGameEvent,
    [onRpsGameEvent]
  );

  useEventSourceListener(
    activeSource,
    // These also give points back or pay them out.
    ["rps_game_completed", "rps_game_cancelled", "rps_game_expired"],
    onRpsGameEnded,
    [onRpsGameEnded]
  );

  useEventSourceListener(
    activeSource,
    ["rps_game_expiring_soon"],
    onRpsGameEvent,
    [onRpsGameEvent]
  );
}
