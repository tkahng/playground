package services

import (
	"context"
	"errors"
	"time"

	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/workers"
)

type JobService interface {
	WithTx(db database.Dbx) JobService
	// En
	EnqueueRpsGameInviteJob(ctx context.Context, job *workers.RpsGameInvitationJobArgs) error
	EnqueueTaskCompletedJob(ctx context.Context, job *workers.TaskCompletedJobArgs) error
	EnqueTaskDueJob(ctx context.Context, job *workers.TaskDueTodayJobArgs) error
	EnqueueAssignedToTaskJob(ctx context.Context, job *workers.AssignedToTaskJobArgs) error
	EnqueueTeamMemberAddedJob(ctx context.Context, job *workers.NewMemberNotificationJobArgs) error
	EnqueueTeamSeatsJob(ctx context.Context, job *workers.TeamSeatsJobArgs) error
	EnqueueCustomerJob(ctx context.Context, job *workers.CustomerJobArgs) error
	EnqueueCustomerDeletedJob(ctx context.Context, job *workers.CustomerDeletedJobArgs) error
	EnqueueOtpMailJob(ctx context.Context, args *workers.OtpEmailJobArgs) error
	EnqueueTeamInvitationJob(ctx context.Context, args *workers.TeamInvitationJobArgs) error
	EnqueueTaskOverdueJob(ctx context.Context, job *workers.TaskOverdueJobArgs) error
	EnqueueTaskStatusChangedJob(ctx context.Context, job *workers.TaskStatusChangedJobArgs) error
	EnqueueProjectStatusChangedJob(ctx context.Context, job *workers.ProjectStatusChangedJobArgs) error
	EnqueueTaskCommentCreatedJob(ctx context.Context, job *workers.TaskCommentCreatedJobArgs) error
	EnqueueTaskCommentMentionJob(ctx context.Context, job *workers.TaskCommentMentionJobArgs) error
	RegisterWorkers(mail OtpMailService, notification Notifier, rpsGame workers.RpsGameExpiryServiceInterface, adapter stores.StorageAdapterInterface, playerNotifier workers.RpsExpiryWarningSender, teamSeats workers.TeamSeatsService, customers workers.CustomerService, deletedCustomers workers.CustomerDeletedService, plans workers.PlanSyncService)
}

type DbJobService struct {
	manager jobs.JobManager
}

// EnqueueRpsGameInviteJob implements [JobService].
func (d *DbJobService) EnqueueRpsGameInviteJob(ctx context.Context, job *workers.RpsGameInvitationJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueTaskCompletedJob implements JobService.
func (d *DbJobService) EnqueueTaskCompletedJob(ctx context.Context, job *workers.TaskCompletedJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		RunAfter:    time.Now().Add(time.Second * 10),
		MaxAttempts: 3,
		UniqueKey:   types.Pointer(`task_completed:` + job.TaskID.String()),
	})
}

// EnqueTaskDueJob queues the message that a task is due soon, for 24 hours before the due date.
// If that time has already passed, nothing is queued. A job that waits for an earlier due date
// of the task is replaced.
func (d *DbJobService) EnqueTaskDueJob(ctx context.Context, job *workers.TaskDueTodayJobArgs) error {
	sendAt := job.DueDate.Add(-taskDueNotice)
	if sendAt.Before(time.Now()) {
		return nil
	}
	uniqueKey := "task_due_today:" + job.TaskID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:      job,
		UniqueKey: &uniqueKey,
		RunAfter:  sendAt,
		// The hourly check doesn't queue this job again once it has run, so it keeps trying for
		// about 17 minutes.
		MaxAttempts: 10,
	})
}

// EnqueueAssignedToTaskJob implements JobService.
func (d *DbJobService) EnqueueAssignedToTaskJob(ctx context.Context, job *workers.AssignedToTaskJobArgs) error {
	uniqueKey := "assigned_to_task:" + job.TaskID.String() + ":" + job.AssigneeMemberID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// WithTx implements JobService.
func (d *DbJobService) WithTx(db database.Dbx) JobService {
	return &DbJobService{
		manager: d.manager.WithTx(db),
	}
}

func (d *DbJobService) EnqueueTeamMemberAddedJob(ctx context.Context, job *workers.NewMemberNotificationJobArgs) error {
	uniqueKey := "new_team_member:" + job.TeamMemberID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueTeamSeatsJob updates the team's seats in Stripe. Call it in the transaction that
// changes the members. The job has no unique key, so a change made while an earlier job
// runs gets a job and attempts of its own.
func (d *DbJobService) EnqueueTeamSeatsJob(ctx context.Context, job *workers.TeamSeatsJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:     job,
		RunAfter: time.Now(),
		// The delay doubles each time, so this keeps trying for about nine hours.
		MaxAttempts: 15,
	})
}

// EnqueueCustomerJob creates the Stripe customer of a user or team, or updates its email and
// name. Call it in the transaction that verifies the user, creates the team, or changes one of
// those values. The job reads them when it runs, so one waiting job for each customer is enough,
// and someone who changes their name again and again doesn't hold up the other jobs.
func (d *DbJobService) EnqueueCustomerJob(ctx context.Context, job *workers.CustomerJobArgs) error {
	var uniqueKey *string
	if job.TeamID != nil {
		uniqueKey = types.Pointer("customer:team:" + job.TeamID.String())
	} else if job.UserID != nil {
		uniqueKey = types.Pointer("customer:user:" + job.UserID.String())
	}
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:      job,
		UniqueKey: uniqueKey,
		RunAfter:  time.Now(),
		// The delay doubles each time, so this keeps trying for about nine hours.
		MaxAttempts: 15,
	})
}

// EnqueueCustomerDeletedJob marks the customer as deleted in Stripe. Call it in the
// transaction that deletes the team or user.
func (d *DbJobService) EnqueueCustomerDeletedJob(ctx context.Context, job *workers.CustomerDeletedJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:     job,
		RunAfter: time.Now(),
		// The delay doubles each time, so this keeps trying for about nine hours.
		MaxAttempts: 15,
	})
}

// EnqueueTeamInvitationJob implements JobService.
func (d *DbJobService) EnqueueTeamInvitationJob(ctx context.Context, args *workers.TeamInvitationJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        args,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueTaskOverdueJob implements JobService.
func (d *DbJobService) EnqueueTaskOverdueJob(ctx context.Context, job *workers.TaskOverdueJobArgs) error {
	uniqueKey := "task_overdue:" + job.TaskID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    job.DueDate.Add(24 * time.Hour),
		MaxAttempts: 3,
	})
}

// EnqueueTaskStatusChangedJob implements JobService.
func (d *DbJobService) EnqueueTaskStatusChangedJob(ctx context.Context, job *workers.TaskStatusChangedJobArgs) error {
	uniqueKey := "task_status_changed:" + job.TaskID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueProjectStatusChangedJob implements JobService.
func (d *DbJobService) EnqueueProjectStatusChangedJob(ctx context.Context, job *workers.ProjectStatusChangedJobArgs) error {
	uniqueKey := "project_status_changed:" + job.ProjectID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueTaskCommentCreatedJob implements JobService.
func (d *DbJobService) EnqueueTaskCommentCreatedJob(ctx context.Context, job *workers.TaskCommentCreatedJobArgs) error {
	uniqueKey := "task_comment_created:" + job.CommentID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// EnqueueTaskCommentMentionJob implements JobService.
func (d *DbJobService) EnqueueTaskCommentMentionJob(ctx context.Context, job *workers.TaskCommentMentionJobArgs) error {
	uniqueKey := "task_comment_mention:" + job.CommentID.String() + ":" + job.MentionedID.String()
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		UniqueKey:   &uniqueKey,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

// RegisterWorkers implements JobService.
func (d *DbJobService) RegisterWorkers(mail OtpMailService, notification Notifier, rpsGame workers.RpsGameExpiryServiceInterface, adapter stores.StorageAdapterInterface, playerNotifier workers.RpsExpiryWarningSender, teamSeats workers.TeamSeatsService, customers workers.CustomerService, deletedCustomers workers.CustomerDeletedService, plans workers.PlanSyncService) {
	jobs.RegisterWorker(d.manager, workers.NewOtpEmailWorker(mail))
	jobs.RegisterWorker(d.manager, workers.NewTeamInvitationWorker(mail))
	jobs.RegisterWorker(d.manager, workers.NewRpsGameInvitationWorker(mail))
	jobs.RegisterWorker(d.manager, workers.NewNewMemberNotificationWorker(notification))
	jobs.RegisterWorker(d.manager, NewAssignedToTaskWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskDueTodayWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskCompletedWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskOverdueWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskStatusChangedWorker(notification))
	jobs.RegisterWorker(d.manager, NewProjectStatusChangedWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskCommentCreatedWorker(notification))
	jobs.RegisterWorker(d.manager, NewTaskCommentMentionWorker(notification))
	jobs.RegisterWorker(d.manager, workers.NewRpsGameExpiryWorker(rpsGame, d.manager))
	jobs.RegisterWorker(d.manager, workers.NewRpsRematchExpiryWorker(rpsGame, d.manager))
	jobs.RegisterWorker(d.manager, workers.NewRpsExpiryWarningWorker(adapter, playerNotifier, d.manager))
	jobs.RegisterWorker(d.manager, workers.NewTeamSeatsWorker(teamSeats))
	jobs.RegisterWorker(d.manager, workers.NewCustomerWorker(customers))
	jobs.RegisterWorker(d.manager, workers.NewCustomerDeletedWorker(deletedCustomers))
	jobs.RegisterWorker(d.manager, workers.NewOldJobsWorker(d.manager, d.manager))
	jobs.RegisterWorker(d.manager, workers.NewPlanSyncWorker(plans, d.manager))
}

// EnqueueOtpMailJob implements JobService.
func (d *DbJobService) EnqueueOtpMailJob(ctx context.Context, job *workers.OtpEmailJobArgs) error {
	return d.manager.Enqueue(ctx, &jobs.EnqueueParams{
		Args:        job,
		RunAfter:    time.Now(),
		MaxAttempts: 3,
	})
}

func NewJobService(manager jobs.JobManager) JobService {
	return &DbJobService{
		manager: manager,
	}
}

type JobServiceDecorator struct {
	Delegate                                  JobService
	EnqueueOtpMailJobFunc                     func(ctx context.Context, job *workers.OtpEmailJobArgs) error
	EnqueueTeamInvitationFunc                 func(ctx context.Context, job *workers.TeamInvitationJobArgs) error
	RegisterWorkersFunc                       func(mail OtpMailService, notification Notifier, rpsGame workers.RpsGameExpiryServiceInterface, adapter stores.StorageAdapterInterface, playerNotifier workers.RpsExpiryWarningSender, teamSeats workers.TeamSeatsService, customers workers.CustomerService, deletedCustomers workers.CustomerDeletedService, plans workers.PlanSyncService)
	EnqueueTeamMemberAddedJobFunc             func(ctx context.Context, job *workers.NewMemberNotificationJobArgs) error
	WithTxFunc                                func(db database.Dbx) JobService
	EnqueueAssignedToTaskJobFunc               func(ctx context.Context, job *workers.AssignedToTaskJobArgs) error
	EnqueTaskDueJobFunc                       func(ctx context.Context, job *workers.TaskDueTodayJobArgs) error
	EnqueueTaskCompletedJobFunc               func(ctx context.Context, job *workers.TaskCompletedJobArgs) error
	EnqueueRpsGameInviteJobFunc               func(ctx context.Context, job *workers.RpsGameInvitationJobArgs) error
	EnqueueTaskOverdueJobFunc                 func(ctx context.Context, job *workers.TaskOverdueJobArgs) error
	EnqueueTaskStatusChangedJobFunc           func(ctx context.Context, job *workers.TaskStatusChangedJobArgs) error
	EnqueueProjectStatusChangedJobFunc        func(ctx context.Context, job *workers.ProjectStatusChangedJobArgs) error
}

// EnqueueRpsGameInviteJob implements [JobService].
func (j *JobServiceDecorator) EnqueueRpsGameInviteJob(ctx context.Context, job *workers.RpsGameInvitationJobArgs) error {
	if j.EnqueueRpsGameInviteJobFunc != nil {
		return j.EnqueueRpsGameInviteJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueRpsGameInviteJob in JobService is nil")
	}
	return j.Delegate.EnqueueRpsGameInviteJob(ctx, job)
}

// EnqueueTaskCompletedJob implements JobService.
func (j *JobServiceDecorator) EnqueueTaskCompletedJob(ctx context.Context, job *workers.TaskCompletedJobArgs) error {
	if j.EnqueueTaskCompletedJobFunc != nil {
		return j.EnqueueTaskCompletedJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueTaskCompletedJob in JobService is nil")
	}
	return j.Delegate.EnqueueTaskCompletedJob(ctx, job)
}

// EnqueTaskDueJob implements JobService.
func (j *JobServiceDecorator) EnqueTaskDueJob(ctx context.Context, job *workers.TaskDueTodayJobArgs) error {
	if j.EnqueTaskDueJobFunc != nil {
		return j.EnqueTaskDueJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueTaskDueJob in JobService is nil")
	}
	return j.Delegate.EnqueTaskDueJob(ctx, job)
}

// EnqueueAssignedToTaskJob implements JobService.
func (j *JobServiceDecorator) EnqueueAssignedToTaskJob(ctx context.Context, job *workers.AssignedToTaskJobArgs) error {
	if j.EnqueueAssignedToTaskJobFunc != nil {
		return j.EnqueueAssignedToTaskJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueAssignedToTaskJob in JobService is nil")
	}
	return j.Delegate.EnqueueAssignedToTaskJob(ctx, job)
}

// WithTx implements JobService.
func (j *JobServiceDecorator) WithTx(db database.Dbx) JobService {
	if j.WithTxFunc != nil {
		return j.WithTxFunc(db)
	}
	return j.Delegate.WithTx(db)
}

// EnqueueTeamMemberAddedJob implements JobService.
func (j *JobServiceDecorator) EnqueueTeamMemberAddedJob(ctx context.Context, job *workers.NewMemberNotificationJobArgs) error {
	if j.EnqueueTeamMemberAddedJobFunc != nil {
		return j.EnqueueTeamMemberAddedJobFunc(ctx, job)
	}
	return j.Delegate.EnqueueTeamMemberAddedJob(ctx, job)
}

// EnqueueTeamInvitationJob implements JobService.
func (j *JobServiceDecorator) EnqueueTeamInvitationJob(ctx context.Context, args *workers.TeamInvitationJobArgs) error {
	if j.EnqueueTeamInvitationFunc != nil {
		return j.EnqueueTeamInvitationFunc(ctx, args)
	}
	return j.Delegate.EnqueueTeamInvitationJob(ctx, args)
}

// RegisterWorkers implements JobService.
func (j *JobServiceDecorator) RegisterWorkers(mail OtpMailService, notification Notifier, rpsGame workers.RpsGameExpiryServiceInterface, adapter stores.StorageAdapterInterface, playerNotifier workers.RpsExpiryWarningSender, teamSeats workers.TeamSeatsService, customers workers.CustomerService, deletedCustomers workers.CustomerDeletedService, plans workers.PlanSyncService) {
	if j.RegisterWorkersFunc != nil {
		j.RegisterWorkersFunc(mail, notification, rpsGame, adapter, playerNotifier, teamSeats, customers, deletedCustomers, plans)
	}
	j.Delegate.RegisterWorkers(mail, notification, rpsGame, adapter, playerNotifier, teamSeats, customers, deletedCustomers, plans)
}

// EnqueueOtpMailJob implements JobService.
func (j *JobServiceDecorator) EnqueueOtpMailJob(ctx context.Context, job *workers.OtpEmailJobArgs) error {
	if j.EnqueueOtpMailJobFunc != nil {
		return j.EnqueueOtpMailJobFunc(ctx, job)
	}
	return j.Delegate.EnqueueOtpMailJob(ctx, job)
}

// EnqueueTaskOverdueJob implements JobService.
func (j *JobServiceDecorator) EnqueueTaskOverdueJob(ctx context.Context, job *workers.TaskOverdueJobArgs) error {
	if j.EnqueueTaskOverdueJobFunc != nil {
		return j.EnqueueTaskOverdueJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueTaskOverdueJob in JobService is nil")
	}
	return j.Delegate.EnqueueTaskOverdueJob(ctx, job)
}

// EnqueueTaskStatusChangedJob implements JobService.
func (j *JobServiceDecorator) EnqueueTaskStatusChangedJob(ctx context.Context, job *workers.TaskStatusChangedJobArgs) error {
	if j.EnqueueTaskStatusChangedJobFunc != nil {
		return j.EnqueueTaskStatusChangedJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueTaskStatusChangedJob in JobService is nil")
	}
	return j.Delegate.EnqueueTaskStatusChangedJob(ctx, job)
}

// EnqueueProjectStatusChangedJob implements JobService.
func (j *JobServiceDecorator) EnqueueProjectStatusChangedJob(ctx context.Context, job *workers.ProjectStatusChangedJobArgs) error {
	if j.EnqueueProjectStatusChangedJobFunc != nil {
		return j.EnqueueProjectStatusChangedJobFunc(ctx, job)
	}
	if j.Delegate == nil {
		return errors.New("delegate for EnqueueProjectStatusChangedJob in JobService is nil")
	}
	return j.Delegate.EnqueueProjectStatusChangedJob(ctx, job)
}

// EnqueueTeamSeatsJob implements JobService.
func (j *JobServiceDecorator) EnqueueTeamSeatsJob(ctx context.Context, job *workers.TeamSeatsJobArgs) error {
	return j.Delegate.EnqueueTeamSeatsJob(ctx, job)
}

// EnqueueCustomerJob implements JobService.
func (j *JobServiceDecorator) EnqueueCustomerJob(ctx context.Context, job *workers.CustomerJobArgs) error {
	return j.Delegate.EnqueueCustomerJob(ctx, job)
}

// EnqueueCustomerDeletedJob implements JobService.
func (j *JobServiceDecorator) EnqueueCustomerDeletedJob(ctx context.Context, job *workers.CustomerDeletedJobArgs) error {
	return j.Delegate.EnqueueCustomerDeletedJob(ctx, job)
}

// EnqueueTaskCommentCreatedJob implements JobService.
func (j *JobServiceDecorator) EnqueueTaskCommentCreatedJob(ctx context.Context, job *workers.TaskCommentCreatedJobArgs) error {
	return j.Delegate.EnqueueTaskCommentCreatedJob(ctx, job)
}

// EnqueueTaskCommentMentionJob implements JobService.
func (j *JobServiceDecorator) EnqueueTaskCommentMentionJob(ctx context.Context, job *workers.TaskCommentMentionJobArgs) error {
	return j.Delegate.EnqueueTaskCommentMentionJob(ctx, job)
}

func NewJobServiceDecorator(enqueuer jobs.JobManager) *JobServiceDecorator {
	var delegate JobService
	if enqueuer != nil {
		delegate = NewJobService(enqueuer)
	}
	return &JobServiceDecorator{
		Delegate: delegate,
	}
}

var _ JobService = (*JobServiceDecorator)(nil)
