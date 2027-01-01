package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/sse"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/workers"
)

type Notifier interface {
	NotifyMembersOfNewMember(ctx context.Context, teamMemberID uuid.UUID) error
	NotifyAssignedToTask(ctx context.Context, taskID uuid.UUID, assignedByMemberID uuid.UUID, assigneeMemberID uuid.UUID) error

	NotifyTaskDueSoon(ctx context.Context, taskID uuid.UUID, dueDate time.Time) error
	NotifyTaskCompleted(ctx context.Context, taskID uuid.UUID, completedByMemberID uuid.UUID, completedAt time.Time) error
	NotifyTaskOverdue(ctx context.Context, taskID uuid.UUID) error
	NotifyTaskStatusChanged(ctx context.Context, taskID uuid.UUID, oldStatus string, newStatus string, changedByMemberID uuid.UUID) error
	NotifyProjectStatusChanged(ctx context.Context, projectID uuid.UUID, oldStatus string, newStatus string, changedByMemberID uuid.UUID) error
	NotifyTaskCommentCreated(ctx context.Context, taskID uuid.UUID, commentID uuid.UUID, authorID uuid.UUID, mentionedIDs []uuid.UUID) error
	NotifyTaskCommentMention(ctx context.Context, taskID uuid.UUID, commentID uuid.UUID, authorID uuid.UUID, mentionedID uuid.UUID) error
}

var _ Notifier = (*DbNotifier)(nil)

func NewDbNotificationPublisher(sseManager sse.Manager, teamService TeamService, adapter stores.StorageAdapterInterface) *DbNotifier {
	return &DbNotifier{
		sseManager:  sseManager,
		teamService: teamService,
		adapter:     adapter,
	}
}

type DbNotifier struct {
	sseManager  sse.Manager
	teamService TeamService
	adapter     stores.StorageAdapterInterface
}

// collectMemberIDs returns unique non-nil UUIDs from nullable pointers.
func collectMemberIDs(ids ...*uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	result := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == nil {
			continue
		}
		if _, ok := seen[*id]; !ok {
			seen[*id] = struct{}{}
			result = append(result, *id)
		}
	}
	return result
}

// notificationRateWindow is the sliding window for per-member per-type rate limiting.
const notificationRateWindow = time.Minute

// notificationRateLimit is the maximum number of notifications of the same type
// a member may receive within notificationRateWindow before further sends are skipped.
const notificationRateLimit = 5

// sendToMembers persists notifications for each member and broadcasts via SSE.
// Members who have explicitly disabled the notification type are excluded.
// Members who have already received notificationRateLimit notifications of the
// same type within notificationRateWindow are also excluded.
func (d *DbNotifier) sendToMembers(ctx context.Context, memberIDs []uuid.UUID, notifType string, payloadBytes []byte, ssePayload any) error {
	return d.send(ctx, memberIDs, notifType, payloadBytes, ssePayload, nil)
}

// send does the work of sendToMembers. If reminderOf is set, the notification is about that
// task's due date, and members who were already told about this date are skipped.
func (d *DbNotifier) send(ctx context.Context, memberIDs []uuid.UUID, notifType string, payloadBytes []byte, ssePayload any, reminderOf *models.Task) error {
	if len(memberIDs) == 0 {
		return nil
	}
	disabledIDs, err := d.adapter.Notification().FindDisabledMemberIDs(ctx, memberIDs, notifType)
	if err != nil {
		return fmt.Errorf("loading notification preferences: %w", err)
	}
	if len(disabledIDs) > 0 {
		disabledSet := make(map[uuid.UUID]struct{}, len(disabledIDs))
		for _, id := range disabledIDs {
			disabledSet[id] = struct{}{}
		}
		filtered := make([]uuid.UUID, 0, len(memberIDs))
		for _, id := range memberIDs {
			if _, skip := disabledSet[id]; !skip {
				filtered = append(filtered, id)
			}
		}
		memberIDs = filtered
		if len(memberIDs) == 0 {
			return nil
		}
	}
	// The due-soon message has only one chance to be sent, and many tasks can be due at the same
	// time. So it has no limit. The hourly check tries the overdue one again.
	var overLimit []uuid.UUID
	if notifType != (notification.TaskDueTodayNotificationData{}).Kind() {
		overLimit, err = d.adapter.Notification().FindMembersOverRateLimit(
			ctx, memberIDs, notifType, time.Now().Add(-notificationRateWindow), notificationRateLimit,
		)
		if err != nil {
			return fmt.Errorf("checking notification rate limit: %w", err)
		}
	}
	if len(overLimit) > 0 {
		overSet := make(map[uuid.UUID]struct{}, len(overLimit))
		for _, id := range overLimit {
			overSet[id] = struct{}{}
		}
		filtered := make([]uuid.UUID, 0, len(memberIDs))
		for _, id := range memberIDs {
			if _, skip := overSet[id]; !skip {
				filtered = append(filtered, id)
			}
		}
		memberIDs = filtered
		if len(memberIDs) == 0 {
			return nil
		}
	}
	// Someone who has left the team can still be a task's assignee, reporter or creator.
	members, err := d.adapter.TeamMember().FindTeamMembers(ctx, &stores.TeamMemberFilter{
		PaginatedInput: stores.PaginatedInput{PerPage: int64(len(memberIDs))},
		Ids:            memberIDs,
		Active:         types.OptionalParam[bool]{IsSet: true, Value: true},
	})
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return nil
	}
	activeIDs := make([]uuid.UUID, 0, len(members))
	notifications := make([]models.Notification, 0, len(members))
	for _, member := range members {
		activeIDs = append(activeIDs, member.ID)
		teamID := member.TeamID // copy to avoid aliasing the loop variable
		notifications = append(notifications, models.Notification{
			TeamMemberID: &member.ID,
			TeamID:       &teamID,
			UserID:       member.UserID,
			Channel:      "team_member_id:" + member.ID.String(),
			Type:         notifType,
			Payload:      payloadBytes,
			Metadata:     map[string]any{},
		})
	}
	// A reminder counts as sent only if its notification is saved.
	err = d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		if reminderOf != nil {
			newIDs, err := d.adapter.Notification().CreateTaskReminders(txCtx, reminderOf.ID, *reminderOf.EndAt, notifType, activeIDs)
			if err != nil {
				return err
			}
			notifications = slices.DeleteFunc(notifications, func(n models.Notification) bool {
				return !slices.Contains(newIDs, *n.TeamMemberID)
			})
		}
		if len(notifications) == 0 {
			return nil
		}
		_, err := d.adapter.Notification().InsertManyNotifications(txCtx, notifications)
		return err
	})
	if err != nil {
		return err
	}
	for _, n := range notifications {
		memberID := *n.TeamMemberID
		if sendErr := d.sseManager.Send("team_member_id:"+memberID.String(), ssePayload); sendErr != nil {
			slog.ErrorContext(ctx, "error sending notification", slog.Any("error", sendErr))
		}
	}
	return nil
}

// NotifyAssignedToTask notifies the assignee that they have been assigned to a task, unless
// they did it themselves.
func (d *DbNotifier) NotifyAssignedToTask(ctx context.Context, taskID uuid.UUID, assignedByMemberID uuid.UUID, assigneeMemberID uuid.UUID) error {
	if assigneeMemberID == assignedByMemberID {
		return nil
	}
	task, err := d.adapter.Task().FindTask(ctx, &stores.TaskFilter{Ids: []uuid.UUID{taskID}})
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted before this job ran
	}
	assigner, err := d.adapter.TeamMember().FindTeamMember(ctx, &stores.TeamMemberFilter{Ids: []uuid.UUID{assignedByMemberID}})
	if err != nil {
		return err
	}
	// A member who leaves the team keeps their row, but it loses its user.
	assignerName := "A former member"
	if assigner != nil && assigner.UserID != nil {
		assignerUser, err := d.adapter.User().FindUser(ctx, &stores.UserFilter{Ids: []uuid.UUID{*assigner.UserID}})
		if err != nil {
			return err
		}
		if assignerUser != nil {
			assignerName = assignerUser.Email
		}
	}
	payload := notification.AssignedToTaskNotificationData{
		AssignedByMemberID: assignedByMemberID,
		AssigneeMemberID:   assigneeMemberID,
		TaskID:             task.ID,
	}
	notificationPayload := notification.NewNotificationPayload(
		"You have been assigned to a task.",
		assignerName+" has assigned you to a task.",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	return d.sendToMembers(ctx, []uuid.UUID{assigneeMemberID}, payload.Kind(), payloadBytes, notificationPayload)
}

// NotifyMembersOfNewMember notifies all existing team members of a new member joining.
func (d *DbNotifier) NotifyMembersOfNewMember(ctx context.Context, teamMemberID uuid.UUID) error {
	newMember, err := d.teamService.FindTeamMemberWithUserAndTeam(ctx, teamMemberID)
	if err != nil {
		return err
	}
	if newMember == nil {
		return nil
	}
	// The member may have been removed before this job ran: the row stays,
	// but active is false and user_id is cleared, so there is nobody to
	// announce.
	if !newMember.Active || newMember.User == nil {
		return nil
	}
	memberIDs, err := d.adapter.TeamMember().FindActiveTeamMemberIDs(ctx, newMember.TeamID)
	if err != nil {
		return err
	}
	payload := notification.NewTeamMemberNotificationData{
		TeamMemberID: teamMemberID,
		TeamID:       newMember.TeamID,
		Email:        newMember.User.Email,
	}
	notificationPayload := notification.NewNotificationPayload(
		"New member joined your team.",
		payload.Email+" has joined your team.",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	recipientIDs := make([]uuid.UUID, 0, len(memberIDs))
	for _, id := range memberIDs {
		if id != teamMemberID {
			recipientIDs = append(recipientIDs, id)
		}
	}
	return d.sendToMembers(ctx, recipientIDs, payload.Kind(), payloadBytes, notificationPayload)
}

// NotifyTaskDueSoon notifies task stakeholders that the task is due within 24 hours. It sends
// nothing if the task has another due date than the one the job was queued for, or if that
// moment has passed. After that, the overdue notification is the right one.
func (d *DbNotifier) NotifyTaskDueSoon(ctx context.Context, taskID uuid.UUID, dueDate time.Time) error {
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted before this job ran
	}
	// Postgres keeps microseconds, and the job has the date as the client sent it.
	if task.EndAt == nil || !task.EndAt.Equal(dueDate.Truncate(time.Microsecond)) {
		slog.DebugContext(ctx, "task has another due date", slog.String("task_id", taskID.String()))
		return nil
	}
	if !time.Now().Before(*task.EndAt) {
		slog.DebugContext(ctx, "task is already due", slog.String("task_id", taskID.String()))
		return nil
	}
	completed, err := d.isTaskCompleted(ctx, task)
	if err != nil {
		return err
	}
	if completed {
		return nil
	}
	payload := notification.TaskDueTodayNotificationData{
		TaskID:  task.ID,
		DueDate: *task.EndAt,
	}
	notificationPayload := notification.NewNotificationPayload(
		"There is a task due soon.",
		task.Name+" is due within 24 hours.",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	memberIDs := collectMemberIDs(task.AssigneeID, task.ReporterID, task.CreatedByMemberID)
	if len(memberIDs) == 0 {
		slog.DebugContext(ctx, "no members to notify", slog.String("task_id", taskID.String()))
		return nil
	}
	return d.send(ctx, memberIDs, payload.Kind(), payloadBytes, notificationPayload, task)
}

// isTaskCompleted reports whether a task counts as completed. Its column says so, because a team
// can choose that for each one.
func (d *DbNotifier) isTaskCompleted(ctx context.Context, task *models.Task) (bool, error) {
	if task.WorkflowStatusID != nil {
		column, err := d.adapter.Task().FindWorkflowStatusByID(ctx, *task.WorkflowStatusID)
		if err != nil {
			return false, err
		}
		if column != nil {
			return column.IsCompleted, nil
		}
	}
	return task.Status == models.TaskStatusDone, nil
}

// NotifyTaskCompleted notifies task stakeholders that the task has been completed.
func (d *DbNotifier) NotifyTaskCompleted(ctx context.Context, taskID uuid.UUID, completedByMemberID uuid.UUID, completedAt time.Time) error {
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted before this job ran
	}
	completed, err := d.isTaskCompleted(ctx, task)
	if err != nil {
		return err
	}
	if !completed {
		return nil // reopened before this job ran
	}
	payload := notification.TaskCompletedNotificationData{
		TaskID:              taskID,
		CompletedByMemberID: completedByMemberID,
		CompletedAt:         completedAt,
	}
	notificationPayload := notification.NewNotificationPayload(
		"Task completed.",
		task.Name+" was completed today.",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	raw := collectMemberIDs(task.AssigneeID, task.ReporterID, task.CreatedByMemberID)
	memberIDs := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if id != completedByMemberID {
			memberIDs = append(memberIDs, id)
		}
	}
	if len(memberIDs) == 0 {
		slog.DebugContext(ctx, "no members to notify", slog.String("task_id", taskID.String()))
		return nil
	}
	return d.sendToMembers(ctx, memberIDs, payload.Kind(), payloadBytes, notificationPayload)
}

// NotifyTaskOverdue notifies task stakeholders that the task is overdue.
func (d *DbNotifier) NotifyTaskOverdue(ctx context.Context, taskID uuid.UUID) error {
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted before this job ran
	}
	completed, err := d.isTaskCompleted(ctx, task)
	if err != nil {
		return err
	}
	if completed {
		slog.DebugContext(ctx, "task already done, skipping overdue notification", slog.String("task_id", taskID.String()))
		return nil
	}
	if task.EndAt == nil || !time.Now().After(*task.EndAt) {
		slog.DebugContext(ctx, "task not overdue", slog.String("task_id", taskID.String()))
		return nil
	}
	payload := notification.TaskOverdueNotificationData{
		TaskID:  task.ID,
		DueDate: *task.EndAt,
	}
	notificationPayload := notification.NewNotificationPayload(
		"Task is overdue.",
		task.Name+" is overdue.",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	memberIDs := collectMemberIDs(task.AssigneeID, task.ReporterID, task.CreatedByMemberID)
	if len(memberIDs) == 0 {
		slog.DebugContext(ctx, "no members to notify for overdue task", slog.String("task_id", taskID.String()))
		return nil
	}
	return d.send(ctx, memberIDs, payload.Kind(), payloadBytes, notificationPayload, task)
}

// NotifyTaskStatusChanged notifies task stakeholders of a status transition (non-done).
func (d *DbNotifier) NotifyTaskStatusChanged(ctx context.Context, taskID uuid.UUID, oldStatus string, newStatus string, changedByMemberID uuid.UUID) error {
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted before this job ran
	}
	payload := notification.TaskStatusChangedNotificationData{
		TaskID:            task.ID,
		OldStatus:         oldStatus,
		NewStatus:         newStatus,
		ChangedByMemberID: changedByMemberID,
	}
	notificationPayload := notification.NewNotificationPayload(
		"Task status changed.",
		task.Name+" status changed from "+oldStatus+" to "+newStatus+".",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	raw := collectMemberIDs(task.AssigneeID, task.ReporterID, task.CreatedByMemberID)
	memberIDs := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if id != changedByMemberID {
			memberIDs = append(memberIDs, id)
		}
	}
	if len(memberIDs) == 0 {
		slog.DebugContext(ctx, "no members to notify for status change", slog.String("task_id", taskID.String()))
		return nil
	}
	return d.sendToMembers(ctx, memberIDs, payload.Kind(), payloadBytes, notificationPayload)
}

// NotifyProjectStatusChanged notifies project stakeholders of a status transition.
func (d *DbNotifier) NotifyProjectStatusChanged(ctx context.Context, projectID uuid.UUID, oldStatus string, newStatus string, changedByMemberID uuid.UUID) error {
	project, err := d.adapter.Task().FindTaskProjectByID(ctx, projectID)
	if err != nil {
		return err
	}
	if project == nil {
		return nil // deleted before this job ran
	}
	payload := notification.ProjectStatusChangedNotificationData{
		ProjectID:         project.ID,
		OldStatus:         oldStatus,
		NewStatus:         newStatus,
		ChangedByMemberID: changedByMemberID,
	}
	notificationPayload := notification.NewNotificationPayload(
		"Project status changed.",
		project.Name+" status changed from "+oldStatus+" to "+newStatus+".",
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	raw := collectMemberIDs(project.AssigneeID, project.ReporterID, project.CreatedByMemberID)
	memberIDs := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if id != changedByMemberID {
			memberIDs = append(memberIDs, id)
		}
	}
	if len(memberIDs) == 0 {
		slog.DebugContext(ctx, "no members to notify for project status change", slog.String("project_id", projectID.String()))
		return nil
	}
	return d.sendToMembers(ctx, memberIDs, payload.Kind(), payloadBytes, notificationPayload)
}

// workers — bridge job args to Notifier methods.

type AssignedToTaskWorker struct {
	notifier Notifier
}

func (a *AssignedToTaskWorker) Work(ctx context.Context, job *jobs.Job[workers.AssignedToTaskJobArgs]) error {
	return a.notifier.NotifyAssignedToTask(ctx, job.Args.TaskID, job.Args.AssignedByMemberID, job.Args.AssigneeMemberID)
}

func NewAssignedToTaskWorker(notifier Notifier) *AssignedToTaskWorker {
	return &AssignedToTaskWorker{notifier: notifier}
}

var _ jobs.Worker[workers.AssignedToTaskJobArgs] = (*AssignedToTaskWorker)(nil)

type TaskDueTodayWorker struct {
	notifier Notifier
}

func (a *TaskDueTodayWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskDueTodayJobArgs]) error {
	return a.notifier.NotifyTaskDueSoon(ctx, job.Args.TaskID, job.Args.DueDate)
}

func NewTaskDueTodayWorker(notifier Notifier) *TaskDueTodayWorker {
	return &TaskDueTodayWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskDueTodayJobArgs] = (*TaskDueTodayWorker)(nil)

type TaskCompletedWorker struct {
	notifier Notifier
}

func (a *TaskCompletedWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskCompletedJobArgs]) error {
	return a.notifier.NotifyTaskCompleted(ctx, job.Args.TaskID, job.Args.CompletedByMemberID, job.Args.CompletedAt)
}

func NewTaskCompletedWorker(notifier Notifier) *TaskCompletedWorker {
	return &TaskCompletedWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskCompletedJobArgs] = (*TaskCompletedWorker)(nil)

type TaskOverdueWorker struct {
	notifier Notifier
}

func (a *TaskOverdueWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskOverdueJobArgs]) error {
	return a.notifier.NotifyTaskOverdue(ctx, job.Args.TaskID)
}

func NewTaskOverdueWorker(notifier Notifier) *TaskOverdueWorker {
	return &TaskOverdueWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskOverdueJobArgs] = (*TaskOverdueWorker)(nil)

type TaskStatusChangedWorker struct {
	notifier Notifier
}

func (a *TaskStatusChangedWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskStatusChangedJobArgs]) error {
	return a.notifier.NotifyTaskStatusChanged(ctx, job.Args.TaskID, job.Args.OldStatus, job.Args.NewStatus, job.Args.ChangedByMemberID)
}

func NewTaskStatusChangedWorker(notifier Notifier) *TaskStatusChangedWorker {
	return &TaskStatusChangedWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskStatusChangedJobArgs] = (*TaskStatusChangedWorker)(nil)

type ProjectStatusChangedWorker struct {
	notifier Notifier
}

func (a *ProjectStatusChangedWorker) Work(ctx context.Context, job *jobs.Job[workers.ProjectStatusChangedJobArgs]) error {
	return a.notifier.NotifyProjectStatusChanged(ctx, job.Args.ProjectID, job.Args.OldStatus, job.Args.NewStatus, job.Args.ChangedByMemberID)
}

func NewProjectStatusChangedWorker(notifier Notifier) *ProjectStatusChangedWorker {
	return &ProjectStatusChangedWorker{notifier: notifier}
}

var _ jobs.Worker[workers.ProjectStatusChangedJobArgs] = (*ProjectStatusChangedWorker)(nil)

// commentExcerpt returns the start of a comment as shown in notifications. Mentions become
// names first, so that the cut can't fall inside a mention's code.
func commentExcerpt(content string) string {
	content = models.MentionsAsNames(content)
	if runes := []rune(content); len(runes) > 100 {
		return string(runes[:100]) + "..."
	}
	return content
}

// NotifyTaskCommentCreated notifies task assignee and reporter of a new comment,
// excluding the author and any members who will receive a separate mention notification.
func (d *DbNotifier) NotifyTaskCommentCreated(ctx context.Context, taskID uuid.UUID, commentID uuid.UUID, authorID uuid.UUID, mentionedIDs []uuid.UUID) error {
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted, and its comments with it
	}
	comment, err := d.adapter.TaskComment().FindTaskCommentByID(ctx, commentID)
	if err != nil {
		return err
	}
	if comment == nil {
		return nil // deleted before this job ran
	}
	excerpt := commentExcerpt(comment.Content)
	payload := notification.TaskCommentCreatedNotificationData{
		TaskID:    taskID,
		CommentID: commentID,
		AuthorID:  authorID,
		TaskName:  task.Name,
		Excerpt:   excerpt,
	}
	notificationPayload := notification.NewNotificationPayload(
		"New comment on task.",
		task.Name+": "+excerpt,
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	excluded := make(map[uuid.UUID]struct{}, 1+len(mentionedIDs))
	excluded[authorID] = struct{}{}
	for _, id := range mentionedIDs {
		excluded[id] = struct{}{}
	}
	raw := collectMemberIDs(task.AssigneeID, task.ReporterID, task.CreatedByMemberID)
	recipients := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if _, skip := excluded[id]; !skip {
			recipients = append(recipients, id)
		}
	}
	if len(recipients) == 0 {
		slog.DebugContext(ctx, "no members to notify for task comment", slog.String("task_id", taskID.String()))
		return nil
	}
	return d.sendToMembers(ctx, recipients, payload.Kind(), payloadBytes, notificationPayload)
}

// NotifyTaskCommentMention notifies a mentioned member that they were @-mentioned in a comment.
func (d *DbNotifier) NotifyTaskCommentMention(ctx context.Context, taskID uuid.UUID, commentID uuid.UUID, authorID uuid.UUID, mentionedID uuid.UUID) error {
	if mentionedID == authorID {
		return nil
	}
	task, err := d.adapter.Task().FindTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil // deleted, and its comments with it
	}
	comment, err := d.adapter.TaskComment().FindTaskCommentByID(ctx, commentID)
	if err != nil {
		return err
	}
	if comment == nil {
		return nil // deleted before this job ran
	}
	excerpt := commentExcerpt(comment.Content)
	payload := notification.TaskCommentMentionNotificationData{
		TaskID:      taskID,
		CommentID:   commentID,
		AuthorID:    authorID,
		MentionedID: mentionedID,
		TaskName:    task.Name,
		Excerpt:     excerpt,
	}
	notificationPayload := notification.NewNotificationPayload(
		"You were mentioned in a task comment.",
		task.Name+": "+excerpt,
		payload,
	)
	payloadBytes, err := json.Marshal(notificationPayload)
	if err != nil {
		return err
	}
	return d.sendToMembers(ctx, []uuid.UUID{mentionedID}, payload.Kind(), payloadBytes, notificationPayload)
}

// workers

type TaskCommentCreatedWorker struct {
	notifier Notifier
}

func (w *TaskCommentCreatedWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskCommentCreatedJobArgs]) error {
	return w.notifier.NotifyTaskCommentCreated(ctx, job.Args.TaskID, job.Args.CommentID, job.Args.AuthorID, job.Args.MentionedIDs)
}

func NewTaskCommentCreatedWorker(notifier Notifier) *TaskCommentCreatedWorker {
	return &TaskCommentCreatedWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskCommentCreatedJobArgs] = (*TaskCommentCreatedWorker)(nil)

type TaskCommentMentionWorker struct {
	notifier Notifier
}

func (w *TaskCommentMentionWorker) Work(ctx context.Context, job *jobs.Job[workers.TaskCommentMentionJobArgs]) error {
	return w.notifier.NotifyTaskCommentMention(ctx, job.Args.TaskID, job.Args.CommentID, job.Args.AuthorID, job.Args.MentionedID)
}

func NewTaskCommentMentionWorker(notifier Notifier) *TaskCommentMentionWorker {
	return &TaskCommentMentionWorker{notifier: notifier}
}

var _ jobs.Worker[workers.TaskCommentMentionJobArgs] = (*TaskCommentMentionWorker)(nil)
