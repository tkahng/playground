import { KanbanBoard } from "@/components/board/kanban-board";
import type { Task } from "@/components/board/task-card";
import { WorkflowSettingsPanel } from "@/components/board/workflow-settings-panel";
import { CenteredSpinner } from "@/components/centered-spinner";
import { Input } from "@/components/ui/input";
import { useDebounce } from "@/components/ui/multiple-selector";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useOnboardingProgress } from "@/hooks/use-onboarding-progress";
import { useProject } from "@/hooks/use-project";
import { useTeam } from "@/hooks/use-team";
import { useTeamPermission } from "@/hooks/use-team-permission";
import {
  BOARD_COLUMN_LIMIT,
  boardTaskList,
  workflowList,
} from "@/lib/task-queries";
import { WorkflowStatus } from "@/schema.types";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { useEffect, useState } from "react";
import { ProjectEditDialog } from "./edit-project-dialog";

// Defined outside component so it has a stable reference — prevents React Query
// from re-running select and producing new array references on every render.
function selectTasks(data: Awaited<ReturnType<typeof boardTaskList>>) {
  const res = data.tasks.map(
    (task): Task => ({
      task,
      name: task.name,
      rank: task.rank,
      workflowStatusId: task.workflow_status_id ?? "",
      content: task.description,
      id: task.id,
    }),
  );
  return { data: res, hasHiddenTasks: data.hasHiddenTasks };
}

export default function ProjectEdit() {
  const { user } = useAuthProvider();
  const { markStep } = useOnboardingProgress();
  const { team } = useTeam();
  const canManageColumns = useTeamPermission("manageColumns");
  const canEditProject = useTeamPermission("editProject");

  useEffect(() => {
    markStep("hasProject");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const { data: project, isLoading: isProjectLoading, error } = useProject();
  const [input, setInput] = useState("");
  const query = useDebounce(input, 300);

  const workflowQueryKey = { key: "workflow-statuses", workflow_id: project?.workflow_id };

  const {
    data: workflowStatuses,
    isLoading: isWorkflowLoading,
    error: workflowError,
  } = useQuery({
    queryKey: [workflowQueryKey],
    queryFn: async (): Promise<WorkflowStatus[]> => {
      if (!project?.workflow_id) return [];
      const workflows = await workflowList(
        user!.tokens.access_token,
        project.team_id,
        { ids: [project.workflow_id], applies_to: ["task"] },
      );
      return workflows?.[0]?.statuses ?? [];
    },
    enabled: !!user?.tokens.access_token && !!project?.workflow_id,
  });

  const columnIds = workflowStatuses?.map((status) => status.id) ?? [];
  const {
    data: tasks,
    isLoading: isTasksLoading,
    error: tasksError,
  } = useQuery({
    select: selectTasks,
    queryKey: [
      { key: "project-tasks", project_id: project?.id, query, columnIds },
    ],
    queryFn: () =>
      boardTaskList(user!.tokens.access_token, project!.id, columnIds, query),
    enabled: !!user?.tokens.access_token && !!project?.id && !!workflowStatuses,
    // Keep the board on screen while the filter or the columns change.
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[0]?.project_id === project?.id
        ? previous
        : undefined,
  });

  if (isProjectLoading || isWorkflowLoading) return <CenteredSpinner />;
  if (error) return <p>Error: {error.message}</p>;
  if (!project) return <p>Project not found</p>;
  // A failed refresh keeps the columns that are already loaded.
  if (workflowError && !workflowStatuses)
    return <p>Could not load the board: {workflowError.message}</p>;
  if (isTasksLoading) return <CenteredSpinner />;
  if (tasksError) return <p>Error: {tasksError.message}</p>;

  return (
    <div className="flex-1 space-y-6 w-full px-4 md:px-8">
      <Link
        to="/teams/$teamSlug/dashboard"
        params={{ teamSlug: team?.slug ?? "" }}
        className="flex items-center gap-2 text-sm text-muted-foreground"
      >
        <ChevronLeft className="h-4 w-4" />
        Back to Projects
      </Link>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-2xl font-bold">{project.name}</h1>
        <div className="flex items-center gap-2">
          {canManageColumns && project.workflow_id && (
            <WorkflowSettingsPanel
              teamId={project.team_id}
              workflowId={project.workflow_id}
              statuses={workflowStatuses ?? []}
              queryKey={workflowQueryKey}
            />
          )}
          {canEditProject && (
            <ProjectEditDialog
              project={{
                description: project.description || "",
                id: project.id,
                name: project.name,
                rank: project.rank,
                status: project.status,
              }}
            />
          )}
        </div>
      </div>
      <div>{project.description}</div>
      <div>
        <Input
          id="search"
          placeholder="Filter tasks..."
          value={input}
          onChange={(e) => setInput(e.target.value)}
          className="h-8 w-full sm:w-[150px] lg:w-[250px]"
        />
      </div>
      {tasks?.hasHiddenTasks && (
        <p className="text-sm text-muted-foreground">
          Showing the first {BOARD_COLUMN_LIMIT} tasks of each column. Use the
          filter to narrow results.
        </p>
      )}
      <KanbanBoard
        cards={tasks?.data ?? []}
        projectId={project.id!}
        workflowStatuses={workflowStatuses ?? []}
      />
    </div>
  );
}
