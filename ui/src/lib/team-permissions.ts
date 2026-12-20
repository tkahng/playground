import { TeamMember, TeamMemberRole } from "@/schema.types";

// What each role can do in a team. Every role can view projects, boards and
// tasks, so viewing has no entry here.
const rolesByAction = {
  comment: ["owner", "member", "guest"],
  createProject: ["owner", "member"],
  editProject: ["owner", "member"],
  deleteProject: ["owner", "member"],
  // Adding, moving and editing.
  editTask: ["owner", "member"],
  deleteTask: ["owner"],
  manageColumns: ["owner"],
  manageMembers: ["owner"],
  inviteMember: ["owner"],
  // Renaming and deleting the team.
  manageTeam: ["owner"],
} satisfies Record<string, TeamMemberRole[]>;

export type TeamAction = keyof typeof rolesByAction;

export function canInTeam(
  member: Pick<TeamMember, "role"> | null | undefined,
  action: TeamAction,
) {
  const roles: TeamMemberRole[] = rolesByAction[action];
  return !!member && roles.includes(member.role);
}
