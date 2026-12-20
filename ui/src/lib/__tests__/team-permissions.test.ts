import { canInTeam, type TeamAction } from "@/lib/team-permissions";
import { TeamMember, TeamMemberRole } from "@/schema.types";
import { describe, expect, it } from "vitest";

const allowed: Record<TeamAction, Record<TeamMemberRole, boolean>> = {
  comment: { owner: true, member: true, guest: true },
  createProject: { owner: true, member: true, guest: false },
  editProject: { owner: true, member: true, guest: false },
  deleteProject: { owner: true, member: true, guest: false },
  editTask: { owner: true, member: true, guest: false },
  deleteTask: { owner: true, member: false, guest: false },
  manageColumns: { owner: true, member: false, guest: false },
  manageMembers: { owner: true, member: false, guest: false },
  inviteMember: { owner: true, member: false, guest: false },
  manageTeam: { owner: true, member: false, guest: false },
};

const actions = Object.keys(allowed) as TeamAction[];

describe("canInTeam", () => {
  it.each(
    actions.flatMap((action) =>
      (["owner", "member", "guest"] as const).map(
        (role) => [role, action, allowed[action][role]] as const,
      ),
    ),
  )("%s, %s: %s", (role, action, expected) => {
    expect(canInTeam({ role } as TeamMember, action)).toBe(expected);
  });

  it.each(actions)("does not allow %s without a known role", (action) => {
    expect(canInTeam(null, action)).toBe(false);
    expect(canInTeam(undefined, action)).toBe(false);
    expect(canInTeam({} as TeamMember, action)).toBe(false);
    expect(canInTeam({ role: "other" } as never, action)).toBe(false);
  });
});
