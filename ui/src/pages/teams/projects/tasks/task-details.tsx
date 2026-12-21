import { Task, TeamMember } from "@/schema.types";
import { format } from "date-fns";
import { TaskStatusBadge } from "../status";

/** A task's values for members who can't edit it. */
export function TaskDetails({
  task,
  members,
}: {
  task: Task;
  members?: TeamMember[] | null;
}) {
  const assignee = members?.find((member) => member.id === task.assignee_id);
  return (
    <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-3 text-sm">
      <dt className="font-medium">Status</dt>
      <dd>
        <TaskStatusBadge status={task.status} />
      </dd>
      <dt className="font-medium">End Date</dt>
      <dd>{task.end_at ? format(task.end_at, "PPP") : "No end date"}</dd>
      <dt className="font-medium">Assignee</dt>
      <dd>
        {task.assignee_id
          ? (assignee?.user?.email ?? "Unknown member")
          : "Unassigned"}
      </dd>
    </dl>
  );
}
