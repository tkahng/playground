import { render } from "@/test/test-utils";
import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/hooks/use-team", () => ({ useTeam: vi.fn() }));

import { WorkflowSettingsPanel } from "@/components/board/workflow-settings-panel";
import { useTeam } from "@/hooks/use-team";
import { ProjectEditDialog } from "@/pages/teams/projects/edit-project-dialog";
import { TeamMemberRole } from "@/schema.types";

function setRole(role: TeamMemberRole | null) {
  vi.mocked(useTeam).mockReturnValue({
    team: { id: "team-1", name: "Acme", slug: "acme" },
    teamMember: role && { id: "member-1", team_id: "team-1", role },
    setTeam: vi.fn(),
  } as unknown as ReturnType<typeof useTeam>);
}

const project = {
  id: "project-1",
  name: "Launch",
  description: "",
  status: "todo" as const,
  rank: 0,
};

// These components check the role themselves, so a page that forgets to can't
// show them to the wrong people.
describe("components that check the role themselves", () => {
  beforeEach(() => vi.clearAllMocks());

  it.each([
    { role: "owner", columns: true, project: true },
    { role: "member", columns: false, project: true },
    { role: "guest", columns: false, project: false },
    { role: null, columns: false, project: false },
  ] as const)(
    "shows $role only what they can use",
    ({ role, columns, project: canEdit }) => {
      setRole(role);
      render(
        <>
          <WorkflowSettingsPanel
            teamId="team-1"
            workflowId="workflow-1"
            statuses={[]}
            queryKey={{}}
          />
          <ProjectEditDialog project={project} />
        </>,
      );

      expect(!!screen.queryByRole("button", { name: "Manage columns" })).toBe(
        columns,
      );
      expect(!!screen.queryByRole("button", { name: "Edit Project" })).toBe(
        canEdit,
      );
    },
  );
});
