package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"

	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/tools/utils"
)

type PaymentService interface {
	Client() PaymentClient

	Adapter() stores.StorageAdapterInterface

	// admin methods
	SyncPerms(ctx context.Context) error
	UpsertPriceProductFromStripe(ctx context.Context) error
	// UpsertProductById and UpsertPriceById save the current state fetched from
	// Stripe. An object that no longer exists there is marked inactive locally.
	UpsertProductById(ctx context.Context, productId string) error
	UpsertPriceById(ctx context.Context, priceId string) error
	FindAndUpsertAllPrices(ctx context.Context) error
	FindAndUpsertAllProducts(ctx context.Context) error
	// ProductWarnings says why an active product, or any of its loaded active
	// prices, can't be sold. It is empty when everything is labelled correctly.
	ProductWarnings(product *models.StripeProduct) []string
	// customer methods
	CreateUserCustomer(ctx context.Context, user *models.User) (*models.StripeCustomer, error)
	// FindOrCreateUserCustomer returns the customer for products sold to a person, such as points.
	FindOrCreateUserCustomer(ctx context.Context, user *models.User) (*models.StripeCustomer, error)
	CreateTeamCustomer(ctx context.Context, team *models.Team, user *models.User) (*models.StripeCustomer, error)
	// FindOrCreateTeamCustomer returns the customer that pays for the team's plan. A new one
	// gets the email of the billing owner.
	FindOrCreateTeamCustomer(ctx context.Context, team *models.Team) (*models.StripeCustomer, error)
	// EnsureUserCustomer creates the customer of a verified user if it is missing, and gives an
	// existing one the user's current email and name. It does nothing if the user was deleted.
	EnsureUserCustomer(ctx context.Context, userID uuid.UUID) error
	// EnsureTeamCustomer creates the customer of a team if it is missing, and gives it the
	// current email of the billing owner and name of the team. It does nothing if the team was
	// deleted.
	EnsureTeamCustomer(ctx context.Context, teamID uuid.UUID) error

	FindCustomerByUserId(ctx context.Context, userId uuid.UUID) (*models.StripeCustomer, error)
	FindCustomerByTeamId(ctx context.Context, teamId uuid.UUID) (*models.StripeCustomer, error)

	CreateBillingPortalSession(ctx context.Context, stripeCustomerId string) (string, error)
	// CreateCheckoutSession creates a Stripe checkout URL for a plan. Plans are only sold to teams.
	CreateCheckoutSession(ctx context.Context, stripeCustomerId string, priceId string) (string, error)
	// CreatePointsCheckoutSession creates a Stripe checkout URL for a one-time points purchase.
	// The points amount is derived from the price's metadata key "points_amount".
	CreatePointsCheckoutSession(ctx context.Context, userID uuid.UUID, stripeCustomerID string, priceID string) (string, error)
	// FulfillPointsCheckout grants the points bought in a payment-mode checkout session.
	// Sessions that are not points purchases, or not paid yet, are accepted without granting.
	FulfillPointsCheckout(ctx context.Context, session *stripe.CheckoutSession) error

	// FindSubscriptionWithPriceBySessionId(ctx context.Context, sessionId string) (*models.StripeSubscription, error)

	FindSubscriptionWithPriceProductBySessionId(ctx context.Context, sessionId string) (*models.StripeSubscription, error)

	UpsertSubscriptionByIds(ctx context.Context, cutomerId string, subscriptionId string) error
	// SyncTeamPlans corrects our copy of the plans of one page of teams, and reports whether
	// there are more pages.
	SyncTeamPlans(ctx context.Context, page int64) (more bool, err error)

	VerifyAndUpdateTeamSubscriptionQuantity(ctx context.Context, teamId uuid.UUID) error

	// RefreshCustomerBillingAccess gives the team's customer the current email of the billing
	// owner and name of the team. It does nothing if the team has no customer yet.
	RefreshCustomerBillingAccess(ctx context.Context, teamId uuid.UUID) error
}

type PaymentClient interface {
	Config() *conf.StripeConfig
	CreateBillingPortalSession(ctx context.Context, customerId string, configurationId string, retunrUrl string) (*stripe.BillingPortalSession, error)
	CreateCheckoutSession(ctx context.Context, customerId string, team *models.Team, priceId string, quantity int64, trialDays *int64) (*stripe.CheckoutSession, error)
	// CreatePointsCheckoutSession creates a one-time payment checkout session for purchasing points.
	// userID and pointsAmount are stored as session metadata for fulfillment in the webhook.
	CreatePointsCheckoutSession(ctx context.Context, customerID, userID string, pointsAmount int64, priceID string) (*stripe.CheckoutSession, error)
	CreateCustomer(ctx context.Context, email string, name *string, metadata *map[string]string) (*stripe.Customer, error)
	CreatePortalConfiguration(ctx context.Context, input ...*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) (string, error)
	FindAllPrices(ctx context.Context) ([]*stripe.Price, error)
	FindAllProducts(ctx context.Context) ([]*stripe.Product, error)
	FindCheckoutSessionByStripeId(ctx context.Context, stripeId string) (*stripe.CheckoutSession, error)
	FindPriceByStripeId(ctx context.Context, stripeId string) (*stripe.Price, error)
	FindProductByStripeId(ctx context.Context, stripeId string) (*stripe.Product, error)
	FindSubscriptionByStripeId(ctx context.Context, stripeId string) (*stripe.Subscription, error)
	ExpireOpenCheckoutSessions(ctx context.Context, customerId string) error
	ListSubscriptions(ctx context.Context, customerId string) ([]*stripe.Subscription, error)
	UpdateCustomer(ctx context.Context, customerId string, params *stripe.CustomerUpdateParams) (*stripe.Customer, error)
	UpdateItemQuantity(ctx context.Context, itemId string, count int64, status models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error)
}

type StripeService struct {
	logger  *slog.Logger
	client  PaymentClient
	adapter stores.StorageAdapterInterface
	ledger  LedgerService
}

// RefreshCustomerBillingAccess implements [PaymentService].
func (s *StripeService) RefreshCustomerBillingAccess(ctx context.Context, teamId uuid.UUID) error {
	filter := &stores.StripeCustomerFilter{TeamIds: []uuid.UUID{teamId}}
	return s.updateCustomer(ctx, filter, func(txCtx context.Context) (string, *string, error) {
		owner, err := s.findBillingOwner(txCtx, teamId)
		if err != nil {
			return "", nil, err
		}
		team, err := s.adapter.TeamGroup().FindTeamByID(txCtx, teamId)
		if err != nil {
			return "", nil, err
		}
		if team == nil {
			return "", nil, apierrors.NotFound("team not found")
		}
		return owner.Email, &team.Name, nil
	})
}

// updateCustomer saves the email and name that current returns, and sends them to Stripe. If
// there is no customer yet, it does nothing: the job that creates it uses the current values.
func (s *StripeService) updateCustomer(ctx context.Context, filter *stores.StripeCustomerFilter, current func(txCtx context.Context) (email string, name *string, err error)) error {
	return s.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Lock before reading the values. Otherwise older ones could reach Stripe last.
		customer, err := s.adapter.Customer().FindCustomerForUpdate(txCtx, filter)
		if err != nil || customer == nil {
			return err
		}
		customer.Email, customer.Name, err = current(txCtx)
		if err != nil {
			return err
		}
		if _, err := s.adapter.Customer().UpdateCustomer(txCtx, customer); err != nil {
			return err
		}

		stripeCtx, cancel := context.WithTimeout(txCtx, stripeCheckTimeout)
		defer cancel()
		_, err = s.client.UpdateCustomer(stripeCtx, customer.ID, &stripe.CustomerUpdateParams{
			Email: &customer.Email,
			// Stripe removes the name if it is empty, and keeps the old one if it isn't sent.
			Name: types.Pointer(stripe.StringValue(customer.Name)),
		})
		if isMissingInStripe(err) {
			s.logger.WarnContext(ctx, "customer to update is not in Stripe", slog.String("customer_id", customer.ID))
			return nil
		}
		return err
	})
}

// findBillingOwner returns the user who manages the team's billing. Every team has one.
func (s *StripeService) findBillingOwner(ctx context.Context, teamId uuid.UUID) (*models.User, error) {
	billingTeamOwner, err := s.adapter.TeamMember().FindTeamMember(ctx, &stores.TeamMemberFilter{
		TeamIds: []uuid.UUID{teamId},
		Active: types.OptionalParam[bool]{
			Value: true,
			IsSet: true,
		},
		Roles: []models.TeamMemberRole{models.TeamMemberRoleOwner},
		HasBillingAccess: types.OptionalParam[bool]{
			Value: true,
			IsSet: true,
		},
	})
	if err != nil {
		return nil, err
	}
	if billingTeamOwner == nil {
		return nil, apierrors.NotFound("active owner member with billing access not found")
	}
	if billingTeamOwner.UserID == nil {
		return nil, errors.New("user id null for billing team owner")
	}
	user, err := s.adapter.User().FindUser(ctx, &stores.UserFilter{
		Ids: []uuid.UUID{*billingTeamOwner.UserID},
	})
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, apierrors.NotFound("user not found for billing team owner")
	}
	return user, nil
}

// Adapter implements PaymentService.
func (srv *StripeService) Adapter() stores.StorageAdapterInterface {
	return srv.adapter
}

var _ PaymentService = (*StripeService)(nil)

func NewPaymentService(
	client PaymentClient,
	adapter stores.StorageAdapterInterface,
	ledger LedgerService,
) PaymentService {
	return &StripeService{
		client:  client,
		logger:  slog.Default(),
		adapter: adapter,
		ledger:  ledger,
	}
}

func (s *StripeService) UpsertSubscriptionFromStripe(ctx context.Context, sub *stripe.Subscription) error {
	if sub == nil {
		return nil
	}
	plan, err := subscriptionFromStripe(sub)
	if err != nil {
		return err
	}
	return s.saveSubscription(ctx, plan)
}

func (s *StripeService) saveSubscription(ctx context.Context, plan *models.StripeSubscription) error {
	if err := s.ensurePrice(ctx, plan.PriceID); err != nil {
		return err
	}
	return s.adapter.Subscription().UpsertSubscription(ctx, plan)
}

func subscriptionFromStripe(sub *stripe.Subscription) (*models.StripeSubscription, error) {
	var item *stripe.SubscriptionItem
	if sub.Items != nil && len(sub.Items.Data) > 0 {
		item = sub.Items.Data[0]
	}
	if item == nil || item.Price == nil {
		return nil, apierrors.NotFound("price not found")
	}
	return &models.StripeSubscription{
		ID:                 sub.ID,
		StripeCustomerID:   sub.Customer.ID,
		Status:             models.StripeSubscriptionStatus(sub.Status),
		Metadata:           sub.Metadata,
		ItemID:             item.ID,
		PriceID:            item.Price.ID,
		Quantity:           item.Quantity,
		CancelAtPeriodEnd:  sub.CancelAtPeriodEnd,
		Created:            utils.Int64ToISODate(sub.Created),
		CurrentPeriodStart: utils.Int64ToISODate(item.CurrentPeriodStart),
		CurrentPeriodEnd:   utils.Int64ToISODate(item.CurrentPeriodEnd),
		EndedAt:            utils.Int64ToOptionalISODate(sub.EndedAt),
		CancelAt:           utils.Int64ToOptionalISODate(sub.CancelAt),
		CanceledAt:         utils.Int64ToOptionalISODate(sub.CanceledAt),
		TrialStart:         utils.Int64ToOptionalISODate(sub.TrialStart),
		TrialEnd:           utils.Int64ToOptionalISODate(sub.TrialEnd),
	}, nil
}

// errCustomerExists is returned instead of creating a second customer for a team or user.
var errCustomerExists = apierrors.Conflict("customer already exists in db")

// createCustomer creates the customer in Stripe and saves it. Calls for the same owner wait
// for each other, so that only the first one creates a customer.
func (srv *StripeService) createCustomer(ctx context.Context, ownerID uuid.UUID, filter *stores.StripeCustomerFilter, customer *models.StripeCustomer, metadata map[string]string) (*models.StripeCustomer, error) {
	var created *models.StripeCustomer
	err := srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		if err := srv.adapter.Customer().LockCustomerOwner(txCtx, ownerID); err != nil {
			return err
		}
		existing, err := srv.adapter.Customer().FindCustomer(txCtx, filter)
		if err != nil {
			return err
		}
		if existing != nil {
			return errCustomerExists
		}
		stripeCtx, cancel := context.WithTimeout(txCtx, stripeCheckTimeout)
		defer cancel()
		stripeCustomer, err := srv.client.CreateCustomer(stripeCtx, customer.Email, customer.Name, &metadata)
		if err != nil {
			return err
		}
		if stripeCustomer == nil {
			return errors.New("no customer found")
		}
		customer.ID = stripeCustomer.ID
		created, err = srv.adapter.Customer().CreateCustomer(txCtx, customer)
		return err
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// CreateTeamCustomer implements PaymentService.
func (srv *StripeService) CreateTeamCustomer(ctx context.Context, team *models.Team, user *models.User) (*models.StripeCustomer, error) {
	return srv.createCustomer(ctx, team.ID, &stores.StripeCustomerFilter{TeamIds: []uuid.UUID{team.ID}}, &models.StripeCustomer{
		Email:        user.Email,
		Name:         &team.Name,
		TeamID:       types.Pointer(team.ID),
		CustomerType: models.StripeCustomerTypeTeam,
	}, map[string]string{
		models.StripeMetadataTeamID:       team.ID.String(),
		models.StripeMetadataCustomerType: string(models.StripeCustomerTypeTeam),
	})
}

// CreateUserCustomer implements PaymentService.
func (srv *StripeService) CreateUserCustomer(ctx context.Context, user *models.User) (*models.StripeCustomer, error) {
	return srv.createCustomer(ctx, user.ID, &stores.StripeCustomerFilter{UserIds: []uuid.UUID{user.ID}}, &models.StripeCustomer{
		Email:        user.Email,
		Name:         user.Name,
		UserID:       types.Pointer(user.ID),
		CustomerType: models.StripeCustomerTypeUser,
	}, map[string]string{
		models.StripeMetadataUserID:       user.ID.String(),
		models.StripeMetadataCustomerType: string(models.StripeCustomerTypeUser),
	})
}

// FindOrCreateUserCustomer implements PaymentService.
func (srv *StripeService) FindOrCreateUserCustomer(ctx context.Context, user *models.User) (*models.StripeCustomer, error) {
	customer, err := srv.FindCustomerByUserId(ctx, user.ID)
	if err != nil || customer != nil {
		return customer, err
	}
	customer, err = srv.CreateUserCustomer(ctx, user)
	if errors.Is(err, errCustomerExists) {
		return srv.FindCustomerByUserId(ctx, user.ID)
	}
	return customer, err
}

// FindOrCreateTeamCustomer implements PaymentService.
func (srv *StripeService) FindOrCreateTeamCustomer(ctx context.Context, team *models.Team) (*models.StripeCustomer, error) {
	customer, err := srv.FindCustomerByTeamId(ctx, team.ID)
	if err != nil || customer != nil {
		return customer, err
	}
	owner, err := srv.findBillingOwner(ctx, team.ID)
	if err != nil {
		return nil, err
	}
	customer, err = srv.CreateTeamCustomer(ctx, team, owner)
	if errors.Is(err, errCustomerExists) {
		return srv.FindCustomerByTeamId(ctx, team.ID)
	}
	return customer, err
}

// EnsureUserCustomer implements PaymentService.
func (srv *StripeService) EnsureUserCustomer(ctx context.Context, userID uuid.UUID) error {
	user, err := srv.adapter.User().FindUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return nil
	}
	if user.EmailVerifiedAt != nil {
		if _, err := srv.FindOrCreateUserCustomer(ctx, user); err != nil {
			return err
		}
	}
	filter := &stores.StripeCustomerFilter{UserIds: []uuid.UUID{userID}}
	return srv.updateCustomer(ctx, filter, func(txCtx context.Context) (string, *string, error) {
		// Read the user again, because they may have changed since.
		user, err := srv.adapter.User().FindUserByID(txCtx, userID)
		if err != nil {
			return "", nil, err
		}
		if user == nil {
			return "", nil, apierrors.NotFound("user not found")
		}
		return user.Email, user.Name, nil
	})
}

// EnsureTeamCustomer implements PaymentService.
func (srv *StripeService) EnsureTeamCustomer(ctx context.Context, teamID uuid.UUID) error {
	team, err := srv.adapter.TeamGroup().FindTeamByID(ctx, teamID)
	if err != nil {
		return err
	}
	if team == nil {
		return nil
	}
	if _, err := srv.FindOrCreateTeamCustomer(ctx, team); err != nil {
		return err
	}
	return srv.RefreshCustomerBillingAccess(ctx, teamID)
}

// FindCustomerByTeamId implements PaymentService.
func (srv *StripeService) FindCustomerByTeamId(ctx context.Context, teamId uuid.UUID) (*models.StripeCustomer, error) {
	return srv.adapter.Customer().FindCustomer(
		ctx,
		&stores.StripeCustomerFilter{
			TeamIds: []uuid.UUID{teamId},
		},
	)
}

// FindCustomerByUserId implements PaymentService.
func (srv *StripeService) FindCustomerByUserId(ctx context.Context, userId uuid.UUID) (*models.StripeCustomer, error) {
	return srv.adapter.Customer().FindCustomer(
		ctx,
		&stores.StripeCustomerFilter{
			UserIds: []uuid.UUID{userId},
		},
	)
}

// VerifyAndUpdateTeamSubscriptionQuantity implements PaymentService.
func (srv *StripeService) VerifyAndUpdateTeamSubscriptionQuantity(ctx context.Context, teamId uuid.UUID) error {
	return srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Lock the customer so updates for one team wait for each other. Otherwise an older
		// count could reach Stripe last.
		customer, err := srv.adapter.Customer().FindCustomerForUpdate(txCtx, &stores.StripeCustomerFilter{
			TeamIds: []uuid.UUID{teamId},
		})
		if err != nil {
			return err
		}
		if customer == nil {
			return nil
		}
		sub, err := srv.adapter.Subscription().FindUnendedSubscriptionByCustomerId(txCtx, customer.ID)
		if err != nil {
			return err
		}
		if sub == nil {
			return nil
		}
		count, err := srv.adapter.TeamMember().CountTeamMembers(txCtx, &stores.TeamMemberFilter{
			TeamIds: []uuid.UUID{teamId},
			Active:  types.OptionalParam[bool]{IsSet: true, Value: true},
		})
		if err != nil {
			return err
		}
		// Always send the count. The saved quantity only changes when the webhook arrives, so
		// it can match the count while Stripe bills a different one.
		if _, err := srv.client.UpdateItemQuantity(txCtx, sub.ItemID, count, sub.Status); err != nil {
			return fmt.Errorf("update seats of team %s to %d in stripe: %w", teamId, count, err)
		}
		return nil
	})
}

func (srv *StripeService) Client() PaymentClient {
	return srv.client
}

func (srv *StripeService) SyncPerms(ctx context.Context) error {
	var errs []error
	for productId, permission := range shared.StripeProductPermissionMap {
		err := func() error {
			product, err := srv.adapter.Product().FindProduct(ctx, &stores.StripeProductFilter{
				Ids: []string{productId},
			})
			if err != nil {
				return err
			}
			if product == nil {
				return apierrors.NotFound("product not found")
			}
			perm, err := srv.adapter.Rbac().FindPermissionByName(ctx, permission)
			if err != nil {
				return err
			}
			if perm == nil {
				return errors.New("permission not found")
			}
			return srv.adapter.Rbac().CreateProductPermissions(ctx, product.ID, perm.ID)
		}()
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (srv *StripeService) UpsertPriceProductFromStripe(ctx context.Context) error {
	var errs []error
	if err := srv.FindAndUpsertAllProducts(ctx); err != nil {
		err = fmt.Errorf("sync products: %w", err)
		// Without Stripe's list something is wrong with the connection or the API key, so leave
		// the prices alone. A single product that failed doesn't stop them.
		if !errors.Is(err, errItemsNotSynced) {
			return err
		}
		errs = append(errs, err)
	}
	if err := srv.FindAndUpsertAllPrices(ctx); err != nil {
		errs = append(errs, fmt.Errorf("sync prices: %w", err))
	}
	return errors.Join(errs...)
}

// errItemsNotSynced is returned by a sync that went through the whole list, but couldn't save
// some of the items.
var errItemsNotSynced = errors.New("some items were not synced")

// itemsNotSynced returns nil if no item failed.
func itemsNotSynced(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", errItemsNotSynced, errors.Join(errs...))
}

// FindAndUpsertAllProducts syncs products from Stripe and deactivates local
// ones that Stripe no longer returns. Rows are deactivated, not deleted,
// because subscriptions and permissions may still reference them. If a product
// can't be saved, the others still are, and the error names the failed ones.
func (srv *StripeService) FindAndUpsertAllProducts(ctx context.Context) error {
	// Read the active rows before calling Stripe: a product inserted by a
	// webhook after Stripe built its list is missing from the list but not
	// deleted, so it must not be a deactivation candidate.
	active, err := srv.listActiveProducts(ctx)
	if err != nil {
		return err
	}
	products, err := srv.client.FindAllProducts(ctx)
	if err != nil {
		return fmt.Errorf("list Stripe products: %w", err)
	}
	// An empty list more likely means a wrong API key than a deleted catalog.
	if len(products) == 0 && len(active) > 0 {
		return fmt.Errorf("stripe returned no products but %d are active locally: check the Stripe API key", len(active))
	}
	var errs []error
	seen := make(map[string]struct{}, len(products))
	for _, product := range products {
		seen[product.ID] = struct{}{}
		err = srv.UpsertProductFromStripe(ctx, product)
		if err != nil {
			errs = append(errs, fmt.Errorf("save product %s: %w", product.ID, err))
		}
	}
	for _, p := range active {
		if _, ok := seen[p.ID]; ok {
			continue
		}
		srv.logger.Info("deactivating product missing from stripe", "product", p.ID)
		p.Active = false
		if err := srv.adapter.Product().UpsertProduct(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("deactivate product %s: %w", p.ID, err))
		}
	}
	return itemsNotSynced(errs)
}

// syncPageSize is the page size used when scanning local products/prices
// during a Stripe sync.
const syncPageSize = 100

// listActiveProducts returns every locally active product. Offset paging needs
// a stable order, so it sorts on the primary key (the default product order
// ties on metadata->'index').
func (srv *StripeService) listActiveProducts(ctx context.Context) ([]*models.StripeProduct, error) {
	filter := &stores.StripeProductFilter{
		PaginatedInput: stores.PaginatedInput{PerPage: syncPageSize},
		SortParams:     stores.SortParams{SortBy: "id", SortOrder: "asc"},
		Active:         types.OptionalParam[bool]{IsSet: true, Value: true},
	}
	var active []*models.StripeProduct
	for {
		page, err := srv.adapter.Product().ListProducts(ctx, filter)
		if err != nil {
			return nil, err
		}
		active = append(active, page...)
		if len(page) < syncPageSize {
			return active, nil
		}
		filter.Page++
	}
}

// isMissingInStripe reports whether Stripe answered that the object does not
// exist. Auth, rate limit and server errors are not a missing object. The status is 404 for an
// unknown ID, and 400 for a change to a deleted customer.
func isMissingInStripe(err error) bool {
	var stripeErr *stripe.Error
	return errors.As(err, &stripeErr) &&
		stripeErr.Code == stripe.ErrorCodeResourceMissing &&
		(stripeErr.HTTPStatusCode == http.StatusNotFound || stripeErr.Param == "id")
}

// UpsertProductById implements PaymentService.
func (srv *StripeService) UpsertProductById(ctx context.Context, productId string) error {
	product, err := srv.client.FindProductByStripeId(ctx, productId)
	if isMissingInStripe(err) {
		return srv.deactivateProduct(ctx, productId)
	}
	if err != nil {
		return fmt.Errorf("fetch product %s from stripe: %w", productId, err)
	}
	return srv.UpsertProductFromStripe(ctx, product)
}

// UpsertPriceById implements PaymentService.
func (srv *StripeService) UpsertPriceById(ctx context.Context, priceId string) error {
	price, err := srv.client.FindPriceByStripeId(ctx, priceId)
	if isMissingInStripe(err) {
		return srv.deactivatePrice(ctx, priceId)
	}
	if err != nil {
		return fmt.Errorf("fetch price %s from stripe: %w", priceId, err)
	}
	return srv.upsertPriceWithProduct(ctx, price)
}

// upsertPriceWithProduct saves the price's product first if we don't have it,
// because the price row references it.
func (srv *StripeService) upsertPriceWithProduct(ctx context.Context, price *stripe.Price) error {
	existing, err := srv.adapter.Product().FindProductById(ctx, price.Product.ID)
	if err != nil {
		return err
	}
	if existing == nil {
		product, err := srv.client.FindProductByStripeId(ctx, price.Product.ID)
		if err != nil {
			return fmt.Errorf("fetch product %s for price %s from stripe: %w", price.Product.ID, price.ID, err)
		}
		if err := srv.UpsertProductFromStripe(ctx, product); err != nil {
			return err
		}
	}
	return srv.UpsertPriceFromStripe(ctx, price)
}

// ensurePrice fetches and saves a price, and its product, if we don't have it.
// Unlike UpsertPriceById it fails when the price is missing in Stripe, because
// the caller is about to reference the row.
func (srv *StripeService) ensurePrice(ctx context.Context, priceId string) error {
	existing, err := srv.adapter.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{priceId}})
	if err != nil || existing != nil {
		return err
	}
	price, err := srv.client.FindPriceByStripeId(ctx, priceId)
	if err != nil {
		return fmt.Errorf("fetch price %s from stripe: %w", priceId, err)
	}
	return srv.upsertPriceWithProduct(ctx, price)
}

// deactivateProduct marks a product that Stripe no longer has as inactive. The
// row is kept because subscriptions may reference it. An unknown product is
// ignored. Both log a warning: a wrong API key looks the same as a deletion.
func (srv *StripeService) deactivateProduct(ctx context.Context, productId string) error {
	existing, err := srv.adapter.Product().FindProductById(ctx, productId)
	if err != nil {
		return err
	}
	if existing == nil {
		srv.logger.WarnContext(ctx, "ignoring unknown product missing from stripe", slog.String("product", productId))
		return nil
	}
	srv.logger.WarnContext(ctx, "deactivating product missing from stripe", slog.String("product", productId))
	existing.Active = false
	return srv.adapter.Product().UpsertProduct(ctx, existing)
}

// deactivatePrice is the price counterpart of deactivateProduct.
func (srv *StripeService) deactivatePrice(ctx context.Context, priceId string) error {
	existing, err := srv.adapter.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{priceId}})
	if err != nil {
		return err
	}
	if existing == nil {
		srv.logger.WarnContext(ctx, "ignoring unknown price missing from stripe", slog.String("price", priceId))
		return nil
	}
	srv.logger.WarnContext(ctx, "deactivating price missing from stripe", slog.String("price", priceId))
	existing.Active = false
	return srv.adapter.Price().UpsertPrice(ctx, existing)
}

func (s *StripeService) UpsertProductFromStripe(ctx context.Context, product *stripe.Product) error {
	if product == nil {
		return nil
	}
	var image *string
	if len(product.Images) > 0 {
		image = &product.Images[0]
	}
	param := &models.StripeProduct{
		ID:          product.ID,
		Active:      product.Active,
		Name:        product.Name,
		Description: &product.Description,
		Image:       image,
		Metadata:    nonNilMetadata(product.Metadata),
	}
	return s.adapter.Product().UpsertProduct(ctx, param)
}

// nonNilMetadata avoids writing NULL into the NOT NULL metadata columns when a
// Stripe object (or a test fixture) carries no metadata map.
func nonNilMetadata(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func (s *StripeService) UpsertPriceFromStripe(ctx context.Context, price *stripe.Price) error {
	if price == nil {
		return nil
	}
	val := &models.StripePrice{
		ID:         price.ID,
		ProductID:  price.Product.ID,
		Active:     price.Active,
		LookupKey:  &price.LookupKey,
		UnitAmount: &price.UnitAmount,
		Currency:   string(price.Currency),
		Type:       models.StripePricingType(price.Type),
		Metadata:   nonNilMetadata(price.Metadata),
	}
	if price.Recurring != nil {
		recur := price.Recurring
		val.Interval = types.Pointer(models.StripePricingPlanInterval(recur.Interval))
		val.IntervalCount = types.Pointer(recur.IntervalCount)
		val.TrialPeriodDays = types.Pointer(recur.TrialPeriodDays)
	}
	return s.adapter.Price().UpsertPrice(ctx, val)
}

// FindAndUpsertAllPrices is the price counterpart of FindAndUpsertAllProducts,
// with the same rules for the snapshot, an empty list and failed items.
func (srv *StripeService) FindAndUpsertAllPrices(ctx context.Context) error {
	active, err := srv.listActivePrices(ctx)
	if err != nil {
		return err
	}
	prices, err := srv.client.FindAllPrices(ctx)
	if err != nil {
		return fmt.Errorf("list Stripe prices: %w", err)
	}
	if len(prices) == 0 && len(active) > 0 {
		return fmt.Errorf("stripe returned no prices but %d are active locally: check the Stripe API key", len(active))
	}
	var errs []error
	seen := make(map[string]struct{}, len(prices))
	for _, price := range prices {
		seen[price.ID] = struct{}{}
		err = srv.UpsertPriceFromStripe(ctx, price)
		if err != nil {
			errs = append(errs, fmt.Errorf("save price %s: %w", price.ID, err))
		}
	}
	for _, p := range active {
		if _, ok := seen[p.ID]; ok {
			continue
		}
		srv.logger.Info("deactivating price missing from stripe", "price", p.ID)
		p.Active = false
		if err := srv.adapter.Price().UpsertPrice(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("deactivate price %s: %w", p.ID, err))
		}
	}
	return itemsNotSynced(errs)
}

// listActivePrices returns every locally active price, paged by primary key.
func (srv *StripeService) listActivePrices(ctx context.Context) ([]*models.StripePrice, error) {
	filter := &stores.StripePriceFilter{
		PaginatedInput: stores.PaginatedInput{PerPage: syncPageSize},
		SortParams:     stores.SortParams{SortBy: "id", SortOrder: "asc"},
		Active:         types.OptionalParam[bool]{IsSet: true, Value: true},
	}
	var active []*models.StripePrice
	for {
		page, err := srv.adapter.Price().ListPrices(ctx, filter)
		if err != nil {
			return nil, err
		}
		active = append(active, page...)
		if len(page) < syncPageSize {
			return active, nil
		}
		filter.Page++
	}
}

func (srv *StripeService) FindSubscriptionWithPriceProductBySessionId(ctx context.Context, sessionId string) (*models.StripeSubscription, error) {
	checkoutSession, err := srv.client.FindCheckoutSessionByStripeId(ctx, sessionId)
	if err != nil {
		return nil, err
	}
	if checkoutSession == nil {
		return nil, errors.New("subscription not found")
	}
	if checkoutSession.Subscription == nil {
		return nil, apierrors.NotFound("subscription not found")
	}

	subscriptions, err := srv.adapter.Subscription().FindSubscriptionsWithPriceProductByIds(ctx, checkoutSession.Subscription.ID)
	if err != nil {
		return nil, err
	}
	if len(subscriptions) == 0 {
		return nil, errors.New("subscription not found")
	}
	subscription := subscriptions[0]

	return subscription, nil
}

func (srv *StripeService) UpsertSubscriptionByIds(ctx context.Context, cutomerId, subscriptionId string) error {
	return srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		return srv.upsertSubscriptionByIds(txCtx, cutomerId, subscriptionId)
	})
}

func (srv *StripeService) upsertSubscriptionByIds(ctx context.Context, cutomerId, subscriptionId string) error {
	// Lock the customer before asking Stripe, so that events for one customer wait for each
	// other. Otherwise an older answer could be saved last.
	customer, err := srv.adapter.Customer().FindCustomerForUpdate(ctx, &stores.StripeCustomerFilter{
		Ids: []string{cutomerId},
	})
	if err != nil {
		return err
	}
	sub, err := srv.client.FindSubscriptionByStripeId(ctx, subscriptionId)
	if err != nil {
		return err
	}
	if sub == nil {
		return errors.New("subscription not found")
	}
	if customer == nil {
		// Teams and users are only deleted after their plan ended. A running subscription without
		// a customer is a fault, so Stripe should send the event again.
		if subscriptionHasEnded(sub) {
			return nil
		}
		return apierrors.NotFound("customer not found")
	}
	return srv.UpsertSubscriptionFromStripe(ctx, sub)
}

// errPlanNotChecked is returned when Stripe can't confirm that the team has no plan yet.
var errPlanNotChecked = apierrors.ServiceUnavailable("We couldn't check your team's plan, so no checkout was started. Try again in a few minutes.")

func (srv *StripeService) CreateCheckoutSession(ctx context.Context, stripeCustomerId string, priceId string) (string, error) {
	var url string
	err := srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		var err error
		url, err = srv.createCheckoutSession(txCtx, stripeCustomerId, priceId)
		return err
	})
	return url, err
}

func (srv *StripeService) createCheckoutSession(ctx context.Context, stripeCustomerId string, priceId string) (string, error) {
	// Deleting the team takes the same lock and then closes its checkouts. Keep the lock until
	// Stripe has returned this one, or the deletion could miss it.
	customer, err := srv.adapter.Customer().FindCustomerForUpdate(ctx, &stores.StripeCustomerFilter{
		Ids: []string{stripeCustomerId},
	})
	if err != nil {
		return "", err
	}
	if customer == nil {
		return "", apierrors.NotFound("customer not found")
	}
	if customer.TeamID == nil {
		return "", apierrors.BadRequest("Plans are only available to teams.")
	}
	team, err := srv.adapter.TeamGroup().FindTeamByID(ctx, *customer.TeamID)
	if err != nil {
		return "", err
	}
	if team == nil {
		return "", apierrors.NotFound("team not found")
	}
	count, err := srv.adapter.TeamMember().CountTeamMembers(ctx, &stores.TeamMemberFilter{
		TeamIds: []uuid.UUID{*customer.TeamID},
		Active:  types.OptionalParam[bool]{IsSet: true, Value: true},
	})
	if err != nil {
		return "", err
	}
	price, err := srv.findSellablePrice(ctx, priceId, models.StripeProductTypeSubscription)
	if err != nil {
		return "", err
	}

	// Ask Stripe and not our copy, which can be late. Close older checkouts first: one that was
	// paid just before shows up as a subscription.
	stripeCtx, cancel := context.WithTimeout(ctx, stripeCheckTimeout)
	defer cancel()
	if err := srv.client.ExpireOpenCheckoutSessions(stripeCtx, stripeCustomerId); err != nil {
		return "", errPlanNotChecked.WithCause(err)
	}
	subscriptions, err := srv.client.ListSubscriptions(stripeCtx, stripeCustomerId)
	if err != nil {
		return "", errPlanNotChecked.WithCause(err)
	}
	if slices.ContainsFunc(subscriptions, isUnended) {
		return "", apierrors.Conflict("There is already a subscription. Use the billing portal to change it or to fix a failed payment.")
	}
	var trialDays *int64
	if len(subscriptions) == 0 {
		available, err := srv.claimTrial(ctx, customer)
		if err != nil {
			return "", err
		}
		if available {
			trialDays = types.Pointer(int64(14))
		}
	}
	sesh, err := srv.client.CreateCheckoutSession(ctx, stripeCustomerId, team, price.ID, count, trialDays)
	if err != nil {
		return "", err
	}
	return sesh.URL, nil
}

func (srv *StripeService) CreateBillingPortalSession(ctx context.Context, stripeCustomerId string) (string, error) {
	team, err := srv.adapter.TeamGroup().FindTeamByStripeCustomerId(ctx, stripeCustomerId)
	if err != nil {
		return "", err
	}
	if team == nil {
		return "", errors.New("team not found")
	}
	returnUrl := srv.client.Config().StripeAppUrl + `/teams/` + team.Slug + `/settings/billing`
	sub, err := srv.adapter.Subscription().FindUnendedSubscriptionByCustomerId(ctx, stripeCustomerId)
	if err != nil {
		return "", err
	}
	if sub == nil {
		return "", apierrors.BadRequest("subscribe to a plan first")
	}
	prods, err := srv.adapter.Product().ListProducts(ctx, &stores.StripeProductFilter{
		PaginatedInput: stores.PaginatedInput{
			PerPage: 100,
		},
		Active:       types.OptionalParam[bool]{IsSet: true, Value: true},
		MetadataType: types.OptionalParam[models.StripeProductType]{IsSet: true, Value: models.StripeProductTypeSubscription},
	})
	if err != nil {
		return "", err
	}
	prodIds := make([]string, len(prods))
	for i, p := range prods {
		prodIds[i] = p.ID
	}
	prices, err := srv.adapter.Price().ListPrices(ctx, &stores.StripePriceFilter{
		PaginatedInput: stores.PaginatedInput{
			PerPage: 100,
		},
		Active:     types.OptionalParam[bool]{IsSet: true, Value: true},
		ProductIds: prodIds,
	})
	if err != nil {
		return "", err
	}
	grouped := mapper.MapToMany(prices, prodIds, func(p *models.StripePrice) string { return p.ProductID })

	configurations := make([]*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams, 0)
	for i, id := range prods {
		price := grouped[i]
		// Stripe rejects a portal product with an empty price list, so a plan
		// whose prices are all archived would break the portal for everyone.
		if len(price) == 0 {
			continue
		}
		con := &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams{
			Product: &id.ID,
			Prices: mapper.Map(price, func(p *models.StripePrice) *string {
				return &p.ID
			}),
		}
		configurations = append(configurations, con)
	}

	config, err := srv.client.CreatePortalConfiguration(ctx, configurations...)
	if err != nil {
		return "", err
	}
	url, err := srv.client.CreateBillingPortalSession(ctx, stripeCustomerId, config, returnUrl)
	if err != nil {
		return "", fmt.Errorf("create billing portal session: %w", err)
	}
	if url == nil {
		return "", errors.New("failed to create checkout session")
	}
	return url.URL, nil
}

// CreatePointsCheckoutSession creates a one-time payment Stripe Checkout URL for purchasing points.
// The points amount is read from the price's metadata key "points_amount" so the client cannot manipulate it.
func (srv *StripeService) CreatePointsCheckoutSession(ctx context.Context, userID uuid.UUID, stripeCustomerID string, priceID string) (string, error) {
	price, err := srv.findSellablePrice(ctx, priceID, models.StripeProductTypePoints)
	if err != nil {
		return "", err
	}
	pointsAmount, err := pricePointsAmount(price)
	if err != nil {
		return "", err
	}
	var url string
	err = srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Deleting the user takes the same lock and then closes their checkouts. Keep the lock
		// until Stripe has returned this one, or the deletion could miss it.
		customer, err := srv.adapter.Customer().FindCustomerForUpdate(txCtx, &stores.StripeCustomerFilter{
			Ids: []string{stripeCustomerID},
		})
		if err != nil {
			return err
		}
		if customer == nil {
			return apierrors.NotFound("customer not found")
		}
		sesh, err := srv.client.CreatePointsCheckoutSession(txCtx, customer.ID, userID.String(), pointsAmount, priceID)
		if err != nil {
			return err
		}
		url = sesh.URL
		return nil
	})
	return url, err
}

// maxFulfillAttempts limits how often points fulfillment is retried after losing a
// race with a concurrent webhook delivery.
const maxFulfillAttempts = 3

// FulfillPointsCheckout implements PaymentService.
func (srv *StripeService) FulfillPointsCheckout(ctx context.Context, session *stripe.CheckoutSession) error {
	if session == nil {
		return nil
	}
	purchaseType := session.Metadata[models.StripeMetadataPurchaseType]
	if purchaseType != models.StripePurchaseTypePoints {
		srv.logger.WarnContext(ctx, "unhandled payment-mode checkout session", slog.String("session_id", session.ID), slog.String("purchase_type", purchaseType))
		return nil
	}
	switch session.PaymentStatus {
	// No payment is required when the total is zero, e.g. a 100% discount. No later
	// event follows, so the points must be granted now.
	case stripe.CheckoutSessionPaymentStatusPaid, stripe.CheckoutSessionPaymentStatusNoPaymentRequired:
	default:
		srv.logger.InfoContext(ctx, "points checkout session not paid, skipping", slog.String("session_id", session.ID), slog.String("payment_status", string(session.PaymentStatus)))
		return nil
	}
	userID, err := uuid.Parse(session.Metadata[models.StripeMetadataUserID])
	if err != nil {
		return apierrors.BadRequest(fmt.Sprintf("invalid user_id in session metadata: %q", session.Metadata[models.StripeMetadataUserID]))
	}
	pointsAmount, err := strconv.ParseInt(session.Metadata[models.StripeMetadataPointsAmount], 10, 64)
	if err != nil || pointsAmount <= 0 {
		return apierrors.BadRequest(fmt.Sprintf("invalid points_amount in session metadata: %q", session.Metadata[models.StripeMetadataPointsAmount]))
	}

	// A concurrent delivery can win the race to create the transfer or the user's
	// wallet. The unique violation rolls this transaction back, so run it again: the
	// ledger then sees whether the session was already credited.
	for range maxFulfillAttempts {
		err = srv.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			// The lock keeps the user from being deleted before the points are saved.
			user, err := srv.adapter.User().FindUserByIDForUpdate(txCtx, userID)
			if err != nil {
				return err
			}
			if user == nil {
				return srv.reportPaymentOfDeletedUser(txCtx, session, userID, pointsAmount)
			}
			return srv.ledger.CreditPointsPurchase(txCtx, PointsPurchaseInput{
				UserID:          userID,
				PointsAmount:    pointsAmount,
				StripeSessionID: session.ID,
			})
		})
		if _, ok := database.IsConflict(err); !ok {
			return err
		}
	}
	return err
}

// reportPaymentOfDeletedUser logs a points payment that nobody can receive, so that a person can
// refund it. It returns no error, because sending the event again can't help.
func (srv *StripeService) reportPaymentOfDeletedUser(ctx context.Context, session *stripe.CheckoutSession, userID uuid.UUID, points int64) error {
	// Stripe can repeat the event of a payment that was credited before the user was deleted.
	credited, err := srv.ledger.CountTransfers(ctx, pointsPurchaseFilter(session.ID))
	if err != nil || credited > 0 {
		return err
	}
	var paymentID string
	if session.PaymentIntent != nil {
		paymentID = session.PaymentIntent.ID
	}
	srv.logger.ErrorContext(ctx, "points were paid for by a user who no longer exists, refund the payment in Stripe",
		slog.String("session_id", session.ID), slog.String("payment_intent", paymentID),
		slog.String("user_id", userID.String()), slog.Int64("points", points))
	return nil
}
