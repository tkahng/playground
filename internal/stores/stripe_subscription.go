package stores

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/utils"
)

type DbSubscriptionStore struct {
	db database.Dbx
}

func NewDbSubscriptionStore(db database.Dbx) *DbSubscriptionStore {
	return &DbSubscriptionStore{
		db: db,
	}
}
func (s *DbSubscriptionStore) WithTx(tx database.Dbx) *DbSubscriptionStore {
	return &DbSubscriptionStore{
		db: tx,
	}
}

// subscriptionGivesAccess matches subscriptions that give the customer the plan.
// A trial also has to be running: its status only changes once the webhook arrives.
func subscriptionGivesAccess() squirrel.Sqlizer {
	return squirrel.And{
		squirrel.Eq{models.StripeSubscriptionTablePrefix.Status: models.StripeSubscriptionAccessStatuses},
		squirrel.Or{
			squirrel.NotEq{models.StripeSubscriptionTablePrefix.Status: models.StripeSubscriptionStatusTrialing},
			squirrel.Gt{models.StripeSubscriptionTablePrefix.TrialEnd: time.Now().Format(time.RFC3339Nano)},
		},
	}
}

func (s *DbSubscriptionStore) FindActiveSubscriptionsByTeamIds(ctx context.Context, teamIds ...uuid.UUID) ([]*models.StripeSubscription, error) {
	if len(teamIds) == 0 {
		return nil, nil
	}
	qs := squirrel.Select()
	qs = SelectStripeSubscriptionColumns(qs, "")
	qs = SelectStripeCustomerColumns(qs, "stripe_customer")
	qs = qs.
		From("billing.stripe_subscriptions").
		Join("billing.stripe_customers ON billing.stripe_subscriptions.stripe_customer_id = billing.stripe_customers.id").
		Where(squirrel.Eq{"billing.stripe_customers.team_id": teamIds}).
		Where(subscriptionGivesAccess()).
		// MapToPointer keeps the last row for each team, so the newest has to come last.
		OrderBy(models.StripeSubscriptionTablePrefix.Created, models.StripeSubscriptionTablePrefix.ID)
	subscriptions, err := database.QueryWithBuilder[*models.StripeSubscription](ctx, s.db, qs.PlaceholderFormat(squirrel.Dollar))
	if err != nil {
		return nil, err
	}
	return mapper.MapToPointer(subscriptions, teamIds, func(s *models.StripeSubscription) uuid.UUID {
		if s == nil || s.StripeCustomer == nil || s.StripeCustomer.TeamID == nil {
			return uuid.Nil
		}
		return *s.StripeCustomer.TeamID
	}), nil
}

func (s *DbSubscriptionStore) FindSubscriptionsWithPriceProductByIds(ctx context.Context, subscriptionIds ...string) ([]*models.StripeSubscription, error) {
	qs := squirrel.Select()
	qs = SelectStripeSubscriptionColumns(qs, "")
	qs = SelectStripeCustomerColumns(qs, "stripe_customer")
	qs = SelectStripePriceColumns(qs, "price")
	qs = SelectStripeProductColumns(qs, "price.product")
	qs = qs.From(models.StripeSubscriptionTableName).
		Join(models.StripeCustomerTableName + " ON " + models.StripeSubscriptionTablePrefix.StripeCustomerID + " = " + models.StripeCustomerTablePrefix.ID).
		Join(models.StripePriceTableName + " ON " + models.StripeSubscriptionTablePrefix.PriceID + " = " + models.StripePriceTablePrefix.ID).
		Join(models.StripeProductTableName + " ON " + models.StripePriceTablePrefix.ProductID + " = " + models.StripeProductTablePrefix.ID).
		Where(squirrel.Eq{models.StripeSubscriptionTablePrefix.ID: subscriptionIds})
	data, err := database.QueryWithBuilder[*models.StripeSubscription](ctx, s.db, qs.PlaceholderFormat(squirrel.Dollar))
	if err != nil {
		return nil, err
	}
	return mapper.MapToPointer(data, subscriptionIds, func(s *models.StripeSubscription) string {
		if s == nil {
			return ""
		}
		return s.ID
	}), nil
}

func (s *DbSubscriptionStore) UpsertSubscription(ctx context.Context, sub *models.StripeSubscription) error {
	q := squirrel.Insert("billing.stripe_subscriptions").
		Columns(
			"id",
			"stripe_customer_id",
			"status",
			"metadata",
			"item_id",
			"price_id",
			"quantity",
			"cancel_at_period_end",
			"created",
			"current_period_start",
			"current_period_end",
			"ended_at",
			"cancel_at",
			"canceled_at",
			"trial_start",
			"trial_end",
		).Values(
		sub.ID,
		sub.StripeCustomerID,
		sub.Status,
		sub.Metadata,
		sub.ItemID,
		sub.PriceID,
		sub.Quantity,
		sub.CancelAtPeriodEnd,
		sub.Created,
		sub.CurrentPeriodStart,
		sub.CurrentPeriodEnd,
		sub.EndedAt,
		sub.CancelAt,
		sub.CanceledAt,
		sub.TrialStart,
		sub.TrialEnd,
	).Suffix("ON CONFLICT (id) DO UPDATE SET " +
		"stripe_customer_id = EXCLUDED.stripe_customer_id," +
		"status = EXCLUDED.status," +
		"metadata = EXCLUDED.metadata," +
		"item_id = EXCLUDED.item_id," +
		"price_id = EXCLUDED.price_id," +
		"quantity = EXCLUDED.quantity," +
		"cancel_at_period_end = EXCLUDED.cancel_at_period_end," +
		"created = EXCLUDED.created," +
		"current_period_start = EXCLUDED.current_period_start," +
		"current_period_end = EXCLUDED.current_period_end," +
		"ended_at = EXCLUDED.ended_at," +
		"cancel_at = EXCLUDED.cancel_at," +
		"canceled_at = EXCLUDED.canceled_at," +
		"trial_start = EXCLUDED.trial_start," +
		"trial_end = EXCLUDED.trial_end")
	_, err := database.ExecWithBuilder(ctx, s.db, q.PlaceholderFormat(squirrel.Dollar))
	return err
}

func (s *DbSubscriptionStore) FindActiveSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
	return s.findSubscriptionByCustomerId(ctx, subscriptionGivesAccess(), customerId)
}

// findSubscriptionByCustomerId returns the customer's newest matching subscription,
// with its price and product.
func (s *DbSubscriptionStore) findSubscriptionByCustomerId(ctx context.Context, condition squirrel.Sqlizer, customerId string) (*models.StripeSubscription, error) {
	qs := squirrel.Select()
	qs = SelectStripeSubscriptionColumns(qs, "")
	qs = SelectStripeCustomerColumns(qs, "stripe_customer")
	qs = SelectStripePriceColumns(qs, "price")
	qs = SelectStripeProductColumns(qs, "price.product")
	qs = qs.
		From(models.StripeSubscriptionTableName).
		Join(models.StripeCustomerTableName+" ON "+models.StripeSubscriptionTablePrefix.StripeCustomerID+" = "+models.StripeCustomerTablePrefix.ID).
		Join(models.StripePriceTableName+" ON "+models.StripeSubscriptionTablePrefix.PriceID+" = "+models.StripePriceTablePrefix.ID).
		Join(models.StripeProductTableName+" ON "+models.StripePriceTablePrefix.ProductID+" = "+models.StripeProductTablePrefix.ID).
		Where(squirrel.Eq{models.StripeSubscriptionTablePrefix.StripeCustomerID: customerId}).
		Where(condition).
		OrderBy(models.StripeSubscriptionTablePrefix.Created+" DESC", models.StripeSubscriptionTablePrefix.ID+" DESC").
		Limit(1)
	subscriptions, err := database.QueryWithBuilder[*models.StripeSubscription](ctx, s.db, qs.PlaceholderFormat(squirrel.Dollar))
	if err != nil || len(subscriptions) == 0 {
		return nil, err
	}
	return subscriptions[0], nil
}

// FindUnendedSubscriptionByCustomerId implements DbSubscriptionStoreInterface.
func (s *DbSubscriptionStore) FindUnendedSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
	active, err := s.FindActiveSubscriptionByCustomerId(ctx, customerId)
	if err != nil || active != nil {
		return active, err
	}
	return s.findSubscriptionByCustomerId(ctx, squirrel.Eq{
		models.StripeSubscriptionTablePrefix.Status: models.StripeSubscriptionUnendedStatuses,
	}, customerId)
}

func (s *DbSubscriptionStore) ListSubscriptions(ctx context.Context, input *StripeSubscriptionListFilter) ([]*models.StripeSubscription, error) {
	limit, offset := input.LimitOffset()
	where := s.filter(input)
	order := s.listSubscriptionOrderByFunc(input)
	data, err := repository.StripeSubscription.Get(
		ctx,
		s.db,
		where,
		order,
		&limit,
		&offset,
	)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *DbSubscriptionStore) listSubscriptionOrderByFunc(input *StripeSubscriptionListFilter) *map[string]string {
	if input == nil {
		return nil
	}
	order := make(map[string]string)
	if slices.Contains(models.StripeSubscriptionTable.Columns, input.SortBy) {
		order[input.SortBy] = strings.ToUpper(input.SortOrder)
	}
	return &order
}

type StripeSubscriptionListFilter struct {
	PaginatedInput
	SortParams
	Q       string                            `query:"q,omitempty" required:"false"`
	Ids     []string                          `query:"ids,omitempty" required:"false" minimum:"1" maximum:"100" format:"uuid"`
	UserIDs []uuid.UUID                       `query:"user_id,omitempty" required:"false" format:"uuid"`
	TeamIDs []uuid.UUID                       `query:"team_id,omitempty" required:"false" format:"uuid"`
	Status  []models.StripeSubscriptionStatus `query:"status,omitempty" required:"false" minimum:"1" maximum:"100" enum:"trialing,active,canceled,incomplete,incomplete_expired,past_due,unpaid,paused"`
	Expand  []string                          `query:"expand,omitempty" required:"false" minimum:"1" maximum:"100" enum:"user,price,product"`
}

func (s *DbSubscriptionStore) filter(filter *StripeSubscriptionListFilter) *map[string]any {
	if filter == nil {
		return nil
	}
	where := map[string]any{}
	if len(filter.Ids) > 0 {
		where[models.StripeSubscriptionTable.ID] = map[string]any{
			"_in": filter.Ids,
		}
	}
	if len(filter.Status) > 0 {
		where[models.StripeSubscriptionTable.Status] = map[string]any{
			"_in": filter.Status,
		}
	}
	customer := map[string]any{}
	if len(filter.UserIDs) > 0 {
		customer[models.StripeCustomerTable.UserID] = map[string]any{
			"_in": filter.UserIDs,
		}
	}
	if len(filter.TeamIDs) > 0 {
		customer[models.StripeCustomerTable.TeamID] = map[string]any{
			"_in": filter.TeamIDs,
		}
	}
	if len(customer) > 0 {
		where[models.StripeSubscriptionTable.StripeCustomer] = customer
	}
	return &where
}

func (s *DbSubscriptionStore) CountSubscriptions(ctx context.Context, filter *StripeSubscriptionListFilter) (int64, error) {
	where := s.filter(filter)
	data, err := repository.StripeSubscription.Count(ctx, s.db, where)
	if err != nil {
		return 0, err
	}
	return data, nil
}

// FindPlanTrialCustomerID implements DbSubscriptionStoreInterface.
func (s *DbSubscriptionStore) FindPlanTrialCustomerID(ctx context.Context, userID uuid.UUID) (string, error) {
	ids, err := database.QueryManySingleColumn[string](ctx, s.db, "SELECT stripe_customer_id FROM billing.plan_trials WHERE user_id = $1", userID)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// SavePlanTrial implements DbSubscriptionStoreInterface.
func (s *DbSubscriptionStore) SavePlanTrial(ctx context.Context, userID uuid.UUID, customerID string) error {
	_, err := database.Exec(ctx, s.db, `INSERT INTO billing.plan_trials (user_id, stripe_customer_id) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET stripe_customer_id = EXCLUDED.stripe_customer_id`, userID, customerID)
	return err
}

func (s *DbSubscriptionStore) DeleteSubscriptionsByCustomerId(ctx context.Context, customerId string) error {
	_, err := repository.StripeSubscription.Delete(ctx, s.db, &map[string]any{
		models.StripeSubscriptionTable.StripeCustomerID: map[string]any{"_eq": customerId},
	})
	return err
}

func SelectStripeSubscriptionColumns(qs squirrel.SelectBuilder, prefix string) squirrel.SelectBuilder {
	qs = qs.
		Column(models.StripeSubscriptionTablePrefix.ID + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.ID))).
		Column(models.StripeSubscriptionTablePrefix.StripeCustomerID + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.StripeCustomerID))).
		Column(models.StripeSubscriptionTablePrefix.Status + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.Status))).
		Column(models.StripeSubscriptionTablePrefix.Metadata + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.Metadata))).
		Column(models.StripeSubscriptionTablePrefix.ItemID + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.ItemID))).
		Column(models.StripeSubscriptionTablePrefix.PriceID + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.PriceID))).
		Column(models.StripeSubscriptionTablePrefix.Quantity + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.Quantity))).
		Column(models.StripeSubscriptionTablePrefix.CancelAtPeriodEnd + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CancelAtPeriodEnd))).
		Column(models.StripeSubscriptionTablePrefix.Created + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.Created))).
		Column(models.StripeSubscriptionTablePrefix.CurrentPeriodStart + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CurrentPeriodStart))).
		Column(models.StripeSubscriptionTablePrefix.CurrentPeriodEnd + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CurrentPeriodEnd))).
		Column(models.StripeSubscriptionTablePrefix.EndedAt + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.EndedAt))).
		Column(models.StripeSubscriptionTablePrefix.CancelAt + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CancelAt))).
		Column(models.StripeSubscriptionTablePrefix.CanceledAt + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CanceledAt))).
		Column(models.StripeSubscriptionTablePrefix.TrialStart + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.TrialStart))).
		Column(models.StripeSubscriptionTablePrefix.TrialEnd + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.TrialEnd))).
		Column(models.StripeSubscriptionTablePrefix.CreatedAt + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.CreatedAt))).
		Column(models.StripeSubscriptionTablePrefix.UpdatedAt + " AS " + utils.Quote(utils.WithPrefix(prefix, models.StripeSubscriptionTable.UpdatedAt)))
	return qs
}

type DbSubscriptionStoreInterface interface {
	// main subscription queries. "Active" means that it gives access to the plan,
	// see models.StripeSubscriptionAccessStatuses.
	FindActiveSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error)
	// FindUnendedSubscriptionByCustomerId returns the active subscription, or else one
	// that gives no access but could still be billed or recovered, see
	// models.StripeSubscriptionUnendedStatuses.
	FindUnendedSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error)
	// main team subscription queries
	FindActiveSubscriptionsByTeamIds(ctx context.Context, teamIds ...uuid.UUID) ([]*models.StripeSubscription, error)
	FindSubscriptionsWithPriceProductByIds(ctx context.Context, subscriptionIds ...string) ([]*models.StripeSubscription, error)
	UpsertSubscription(ctx context.Context, sub *models.StripeSubscription) error
	// FindPlanTrialCustomerID returns the customer that the user's free trial belongs to, or "".
	FindPlanTrialCustomerID(ctx context.Context, userID uuid.UUID) (string, error)
	// SavePlanTrial gives the user's free trial to a customer.
	SavePlanTrial(ctx context.Context, userID uuid.UUID, customerID string) error
	ListSubscriptions(ctx context.Context, input *StripeSubscriptionListFilter) ([]*models.StripeSubscription, error)
	CountSubscriptions(ctx context.Context, filter *StripeSubscriptionListFilter) (int64, error)
	DeleteSubscriptionsByCustomerId(ctx context.Context, customerId string) error
}
