package stores

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/tools/mapper"
)

type DbTaskCommentStoreInterface interface {
	CreateTaskComment(ctx context.Context, comment *models.TaskComment) (*models.TaskComment, error)
	FindTaskCommentByID(ctx context.Context, id uuid.UUID) (*models.TaskComment, error)
	ListTaskComments(ctx context.Context, taskID uuid.UUID) ([]*models.TaskComment, error)
	UpdateTaskComment(ctx context.Context, comment *models.TaskComment) (*models.TaskComment, error)
	DeleteTaskComment(ctx context.Context, id uuid.UUID) error
	WithTx(db database.Dbx) *DbTaskCommentStore
}

type DbTaskCommentStore struct {
	db database.Dbx
}

var _ DbTaskCommentStoreInterface = (*DbTaskCommentStore)(nil)

func NewDbTaskCommentStore(db database.Dbx) *DbTaskCommentStore {
	return &DbTaskCommentStore{db: db}
}

func (s *DbTaskCommentStore) WithTx(db database.Dbx) *DbTaskCommentStore {
	return &DbTaskCommentStore{db: db}
}

func (s *DbTaskCommentStore) CreateTaskComment(ctx context.Context, comment *models.TaskComment) (*models.TaskComment, error) {
	return repository.TaskComment.PostOne(ctx, s.db, comment)
}

func (s *DbTaskCommentStore) FindTaskCommentByID(ctx context.Context, id uuid.UUID) (*models.TaskComment, error) {
	comment, err := repository.TaskComment.GetOne(ctx, s.db, &map[string]any{
		"id": map[string]any{"_eq": id},
	})
	if err != nil || comment == nil {
		return nil, err
	}
	return comment, s.loadAuthors(ctx, comment)
}

func (s *DbTaskCommentStore) ListTaskComments(ctx context.Context, taskID uuid.UUID) ([]*models.TaskComment, error) {
	comments, err := repository.TaskComment.Get(ctx, s.db,
		&map[string]any{
			"task_id": map[string]any{"_eq": taskID},
		},
		&map[string]string{"created_at": "asc"},
		nil,
		nil,
	)
	if err != nil {
		return nil, err
	}
	return comments, s.loadAuthors(ctx, comments...)
}

// loadAuthors sets the member who wrote each comment, and their user. Someone who has left the
// team is an inactive member without a user.
func (s *DbTaskCommentStore) loadAuthors(ctx context.Context, comments ...*models.TaskComment) error {
	if len(comments) == 0 {
		return nil
	}
	members, err := NewDbTeamMemberStore(s.db).LoadTeamMembersByIds(ctx, mapper.Map(comments, func(c *models.TaskComment) uuid.UUID {
		return c.CreatedByMemberID
	})...)
	if err != nil {
		return err
	}
	var userIDs []uuid.UUID
	for i, member := range members {
		comments[i].CreatedByMember = member
		if member != nil && member.UserID != nil {
			userIDs = append(userIDs, *member.UserID)
		}
	}
	if len(userIDs) == 0 {
		return nil
	}
	users, err := LoadUsersByUserIds(ctx, s.db, userIDs...)
	if err != nil {
		return err
	}
	usersByID := mapper.ToMap(users, func(u *models.User) uuid.UUID { return u.ID })
	for _, member := range members {
		if member != nil && member.UserID != nil {
			member.User = usersByID[*member.UserID]
		}
	}
	return nil
}

func (s *DbTaskCommentStore) UpdateTaskComment(ctx context.Context, comment *models.TaskComment) (*models.TaskComment, error) {
	return repository.TaskComment.PutOne(ctx, s.db, comment)
}

func (s *DbTaskCommentStore) DeleteTaskComment(ctx context.Context, id uuid.UUID) error {
	_, err := repository.TaskComment.Delete(ctx, s.db, &map[string]any{
		"id": map[string]any{"_eq": id},
	})
	return err
}
