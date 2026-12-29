-- migrate:up
-- Who was already told that a task is due or overdue, for each due date. It is separate from
-- messaging.notifications, because people can delete those.
CREATE TABLE messaging.task_reminders (
    task_id        uuid        NOT NULL REFERENCES task.tasks (id) ON DELETE CASCADE ON UPDATE CASCADE,
    team_member_id uuid        NOT NULL REFERENCES org.team_members (id) ON DELETE CASCADE ON UPDATE CASCADE,
    type           text        NOT NULL,
    due_date       timestamptz NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (task_id, team_member_id, type, due_date)
);
CREATE INDEX task_reminders_team_member_id_idx ON messaging.task_reminders (team_member_id);

-- migrate:down
DROP TABLE IF EXISTS messaging.task_reminders;
