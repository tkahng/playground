import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import { client } from "@/lib/client";
import { errorStatus, teamAccessQuery } from "@/lib/team-access";
import { TeamMemberNotification } from "@/schema.types";
import {
  useEventSource,
  useEventSourceListener,
} from "@react-nano/use-event-source";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";

const SSE_EVENTS = [
  "new_team_member",
  "assigned_to_task",
  "task_due_today",
  "task_completed",
  "task_overdue",
  "task_status_changed",
  "project_status_changed",
  "task_comment_created",
  "task_comment_mention",
];

// Ticket TTL is 60 s; refresh every 55 s to ensure the URL stays valid on reconnect.
const TICKET_REFRESH_MS = 55_000;

// Inner component — only mounted when a valid ticket URL is ready.
function SSEListener({ url, teamMemberId }: { url: string; teamMemberId: string }) {
  const [eventSource] = useEventSource(url, false);
  const queryClient = useQueryClient();

  const refresh = useCallback(() => {
    queryClient.invalidateQueries({
      queryKey: ["team-member-notifications", teamMemberId],
    });
    queryClient.invalidateQueries({
      queryKey: ["team-member-notifications-unread-count", teamMemberId],
    });
  }, [queryClient, teamMemberId]);

  useEventSourceListener(
    eventSource,
    SSE_EVENTS,
    (evt) => {
      const n = JSON.parse(evt.data) as TeamMemberNotification;
      toast.info(n.notification.title, { description: n.notification.body });
      refresh();
    },
    [refresh],
  );

  // The browser connected again after the server closed the stream. Load what was missed.
  useEventSourceListener(eventSource, ["open"], refresh, [refresh]);
  return null;
}

function TeamNotification() {
  const { user } = useAuthProvider();
  const { team, teamMember } = useTeam();
  const queryClient = useQueryClient();
  const [ticket, setTicket] = useState<{
    memberId: string;
    value: string;
  } | null>(null);

  const accessToken = user?.tokens.access_token;
  const memberId = teamMember?.id;
  const teamSlug = team?.slug;

  useEffect(() => {
    if (!accessToken || !memberId || !teamSlug) return;
    let active = true;
    let interval: ReturnType<typeof setInterval> | undefined;
    // Set after a 403, until the server confirms that the user is a member.
    let accessInDoubt = false;
    let signInFailed = false;

    const start = () => {
      clearInterval(interval);
      interval = setInterval(refresh, TICKET_REFRESH_MS);
    };

    // Loads the team again. The team layout uses the same query: it saves a new
    // membership, and sends the user away if they have none.
    const checkAccess = async () => {
      clearInterval(interval);
      try {
        await queryClient.fetchQuery(teamAccessQuery(user, teamSlug));
        accessInDoubt = false;
      } catch (err) {
        const status = errorStatus(err);
        if (status === 403) return;
        if (status === 401) signInFailed = true;
      }
      if (active) start();
    };

    const requestTicket = async () => {
      try {
        const { data, response } = await client.POST(
          "/api/team-members/{team-member-id}/sse/ticket",
          {
            headers: { Authorization: `Bearer ${accessToken}` },
            params: { path: { "team-member-id": memberId } },
          },
        );
        if (active && data) setTicket({ memberId, value: data.ticket });
        return response.status;
      } catch (err) {
        console.warn("SSE ticket fetch failed, will retry at next interval", err);
      }
    };

    const refresh = async () => {
      if (!accessInDoubt) {
        const status = await requestTicket();
        if (!active) return;
        accessInDoubt = status === 403;
        // A 403 also comes when the user joined the team again and has a new
        // membership, which the check saves. A 401 is an expired sign-in: check
        // once per sign-in.
        if (!accessInDoubt && (status !== 401 || signInFailed)) return;
      }
      await checkAccess();
    };

    start();
    refresh();
    return () => {
      active = false;
      clearInterval(interval);
    };
    // The rest of the user doesn't matter here, only who is signed in.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accessToken, memberId, teamSlug, queryClient]);

  if (!ticket || ticket.memberId !== memberId) return null;

  return (
    // The key starts over for each ticket. Without it, useEventSource keeps returning the
    // previous connection, which is closed.
    <SSEListener
      key={ticket.value}
      url={`/api/team-members/${ticket.memberId}/sse?ticket=${ticket.value}`}
      teamMemberId={ticket.memberId}
    />
  );
}

export default TeamNotification;
