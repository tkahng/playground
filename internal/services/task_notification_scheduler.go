package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/workers"
)

// taskDueNotice is how long before its due date people are told that a task is due soon.
const taskDueNotice = 24 * time.Hour

// taskDueLookahead is how far before that moment the hourly check queues the message. It only
// looks at tasks whose moment is still to come, because it can't tell later whether a task got
// its due date in time. A day ahead leaves room for the app being down.
const taskDueLookahead = 24 * time.Hour

// TaskNotificationScheduler periodically enqueues due-soon and overdue notification jobs
// for tasks that were not caught by the on-demand triggers.
type TaskNotificationScheduler struct {
	taskStore  stores.DbTaskStoreInterface
	jobService JobService
	interval   time.Duration
}

func NewTaskNotificationScheduler(taskStore stores.DbTaskStoreInterface, jobService JobService) *TaskNotificationScheduler {
	return &TaskNotificationScheduler{
		taskStore:  taskStore,
		jobService: jobService,
		interval:   time.Hour,
	}
}

func (s *TaskNotificationScheduler) Run(ctx context.Context) {
	s.schedule(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.schedule(ctx)
		}
	}
}

// RunOnce executes one scheduling pass without starting the ticker loop. Used in tests.
func (s *TaskNotificationScheduler) RunOnce(ctx context.Context) {
	s.schedule(ctx)
}

func (s *TaskNotificationScheduler) schedule(ctx context.Context) {
	s.enqueueDueSoon(ctx)
	s.enqueueOverdue(ctx)
}

func (s *TaskNotificationScheduler) enqueueDueSoon(ctx context.Context) {
	from := time.Now().Add(taskDueNotice)
	tasks, err := s.taskStore.FindUncompletedTasksDueBetween(ctx, from, from.Add(taskDueLookahead))
	if err != nil {
		slog.ErrorContext(ctx, "task_notification_scheduler: find due soon", slog.Any("error", err))
		return
	}
	for _, task := range tasks {
		if task.EndAt == nil {
			continue
		}
		if err := s.jobService.EnqueTaskDueJob(ctx, &workers.TaskDueTodayJobArgs{
			TaskID:  task.ID,
			DueDate: *task.EndAt,
		}); err != nil {
			slog.ErrorContext(ctx, "task_notification_scheduler: enqueue due soon", slog.Any("error", err), slog.String("task_id", task.ID.String()))
		}
	}
}

func (s *TaskNotificationScheduler) enqueueOverdue(ctx context.Context) {
	tasks, err := s.taskStore.FindTasksOverdue(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "task_notification_scheduler: find overdue", slog.Any("error", err))
		return
	}
	for _, task := range tasks {
		if task.EndAt == nil {
			continue
		}
		if err := s.jobService.EnqueueTaskOverdueJob(ctx, &workers.TaskOverdueJobArgs{
			TaskID:  task.ID,
			DueDate: *task.EndAt,
		}); err != nil {
			slog.ErrorContext(ctx, "task_notification_scheduler: enqueue overdue", slog.Any("error", err), slog.String("task_id", task.ID.String()))
		}
	}
}
