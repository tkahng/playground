import { useTeam } from "@/hooks/use-team";
import { canInTeam, type TeamAction } from "@/lib/team-permissions";

/** Whether the current member can do this in the current team. */
export function useTeamPermission(action: TeamAction) {
  const { teamMember } = useTeam();
  return canInTeam(teamMember, action);
}
