/**
 * Query keys for projects and tasks. Pages load with them and forms refresh with them, so that
 * the two can't differ: a refresh with another key does nothing, without an error.
 */
export const taskQueryKeys = {
  task: (taskId?: string) => [{ key: "task", task_id: taskId }] as const,
  project: (projectId?: string) =>
    [{ key: "project", project_id: projectId }] as const,
  /** Every load of a project's board, whatever its filter and columns. */
  projectTasks: (projectId?: string) =>
    [{ key: "project-tasks", project_id: projectId }] as const,
  /** Every page of the project list. */
  projectList: () => [{ key: "projects-list" }] as const,
};
