package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/form"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
)

type StripeClient struct {
	config *conf.StripeConfig
	// client retries a failed call, as Stripe does by default.
	client *stripe.Client
	// txClient is for calls made inside a database transaction. It doesn't retry, because a
	// slow call holds locks and a database connection.
	txClient *stripe.Client
}

// UpdateItemQuantity implements services.PaymentClient.
func (c *StripeClient) UpdateItemQuantity(ctx context.Context, itemId string, count int64, status models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
	return c.txClient.V1SubscriptionItems.Update(ctx, itemId, itemQuantityParams(count, status))
}

// itemQuantityParams invoices the prorated change at once, except on unpaid and paused
// plans. Stripe's default waits for the next invoice, which can be months away on a yearly
// plan. A removed seat becomes a credit for later invoices, not a refund. The price is left
// out because the saved one can be older than the plan in Stripe, and sending it would undo
// a plan switch.
func itemQuantityParams(count int64, status models.StripeSubscriptionStatus) *stripe.SubscriptionItemUpdateParams {
	params := &stripe.SubscriptionItemUpdateParams{
		Quantity: stripe.Int64(count),
	}
	switch status {
	case models.StripeSubscriptionStatusPaused:
		// Stripe rejects any proration setting on a paused plan, and charges nothing until it
		// resumes.
	case models.StripeSubscriptionStatusUnpaid:
		params.ProrationBehavior = stripe.String("none")
	default:
		params.ProrationBehavior = stripe.String("always_invoice")
	}
	return params
}

func NewPaymentClient(bld conf.StripeConfig) *StripeClient {
	// Some calls are made inside a database transaction. Stripe's default of 80 seconds would
	// hold the connection for too long.
	httpClient := &http.Client{Timeout: 10 * time.Second}
	client := stripe.NewClient(bld.ApiKey, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		HTTPClient: httpClient,
	})))
	// The seat job retries by itself, and a person can try again. Stripe's own retries would
	// use up the job's time limit and hold the locks longer.
	txClient := stripe.NewClient(bld.ApiKey, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		HTTPClient:        httpClient,
		MaxNetworkRetries: stripe.Int64(0),
	})))
	return &StripeClient{
		config:   &bld,
		client:   client,
		txClient: txClient,
	}
}

func (c *StripeClient) UpdateCustomer(ctx context.Context, customerId string, params *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
	return c.txClient.V1Customers.Update(ctx, customerId, params)
}

func (c *StripeClient) Config() *conf.StripeConfig {
	return c.config
}

func (c *StripeClient) CreateCustomer(ctx context.Context, email string, name *string, metadata *map[string]string) (*stripe.Customer, error) {
	params := &stripe.CustomerCreateParams{
		Name:  name,
		Email: stripe.String(email),
	}
	if metadata != nil {
		params.Metadata = *metadata
	}
	return c.client.V1Customers.Create(ctx, params)
}

func (c *StripeClient) FindAllProducts(ctx context.Context) ([]*stripe.Product, error) {
	var data []*stripe.Product
	for prod, err := range c.client.V1Products.List(ctx, nil).All(ctx) {
		// Surface paging errors: callers treat this list as the full set of
		// products in Stripe, so a silently truncated list would be wrong.
		if err != nil {
			return nil, err
		}
		data = append(data, prod)
	}
	return data, nil
}

func (c *StripeClient) FindAllPrices(ctx context.Context) ([]*stripe.Price, error) {
	var data []*stripe.Price
	for price, err := range c.client.V1Prices.List(ctx, nil).All(ctx) {
		if err != nil {
			return nil, err
		}
		data = append(data, price)
	}
	return data, nil
}

func (c *StripeClient) FindProductByStripeId(ctx context.Context, stripeId string) (*stripe.Product, error) {
	return c.client.V1Products.Retrieve(ctx, stripeId, nil)
}

func (c *StripeClient) FindPriceByStripeId(ctx context.Context, stripeId string) (*stripe.Price, error) {
	return c.client.V1Prices.Retrieve(ctx, stripeId, nil)
}

// FindSubscriptionByStripeId is called inside a database transaction.
func (c *StripeClient) FindSubscriptionByStripeId(ctx context.Context, stripeId string) (*stripe.Subscription, error) {
	return c.txClient.V1Subscriptions.Retrieve(ctx, stripeId, nil)
}

// find stripe subscription by stripe id
func (c *StripeClient) FindCheckoutSessionByStripeId(ctx context.Context, stripeId string) (*stripe.CheckoutSession, error) {
	return c.client.V1CheckoutSessions.Retrieve(ctx, stripeId, nil)
}

// ExpireOpenCheckoutSessions closes every checkout the customer could still pay. It fails if
// one of them can't be closed, for example because it was paid in the meantime.
func (c *StripeClient) ExpireOpenCheckoutSessions(ctx context.Context, customerId string) error {
	sessions := c.txClient.V1CheckoutSessions.List(ctx, &stripe.CheckoutSessionListParams{
		Customer: stripe.String(customerId),
		Status:   stripe.String(string(stripe.CheckoutSessionStatusOpen)),
	})
	// Collect them first, because closing one changes the list that is being paged through.
	var ids []string
	for sesh, err := range sessions.All(ctx) {
		if isUnknownCustomer(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("list open checkouts: %w", err)
		}
		ids = append(ids, sesh.ID)
	}
	for _, id := range ids {
		if _, err := c.txClient.V1CheckoutSessions.Expire(ctx, id, nil); err != nil {
			return fmt.Errorf("close checkout %s: %w", id, err)
		}
	}
	return nil
}

// ListSubscriptions returns all of the customer's subscriptions, including ended ones.
func (c *StripeClient) ListSubscriptions(ctx context.Context, customerId string) ([]*stripe.Subscription, error) {
	list := c.txClient.V1Subscriptions.List(ctx, &stripe.SubscriptionListParams{
		Customer: stripe.String(customerId),
		Status:   stripe.String("all"),
	})
	var subscriptions []*stripe.Subscription
	for sub, err := range list.All(ctx) {
		if isUnknownCustomer(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("list subscriptions: %w", err)
		}
		subscriptions = append(subscriptions, sub)
	}
	return subscriptions, nil
}

// isUnknownCustomer reports whether a list was asked for a customer that Stripe doesn't have, so
// there is nothing to list. Stripe answers 400 here, not 404.
func isUnknownCustomer(err error) bool {
	var stripeErr *stripe.Error
	return errors.As(err, &stripeErr) &&
		stripeErr.Code == stripe.ErrorCodeResourceMissing &&
		stripeErr.Param == "customer"
}

// CreateCheckoutSession starts a subscription checkout. The team ID goes on the subscription,
// and Stripe copies it to each invoice, under parent.subscription_details. Going back from the
// checkout opens the team's billing page, which offers the plans again.
func (c *StripeClient) CreateCheckoutSession(ctx context.Context, customerId string, team *models.Team, priceId string, quantity int64, trialDays *int64) (*stripe.CheckoutSession, error) {
	lineParams := []*stripe.CheckoutSessionCreateLineItemParams{
		{
			Price:    stripe.String(priceId),
			Quantity: stripe.Int64(quantity),
		},
	}
	customerUpdateParams := &stripe.CheckoutSessionCreateCustomerUpdateParams{
		Address: stripe.String("auto"),
	}
	subscriptionParams := &stripe.CheckoutSessionCreateSubscriptionDataParams{
		Metadata:        map[string]string{models.StripeMetadataTeamID: team.ID.String()},
		TrialPeriodDays: trialDays,
	}

	sessionParams := &stripe.CheckoutSessionCreateParams{
		AutomaticTax: &stripe.CheckoutSessionCreateAutomaticTaxParams{
			Enabled: stripe.Bool(true),
		},
		Customer:                  stripe.String(customerId),
		AllowedPaymentMethodTypes: stripe.StringSlice([]string{string(stripe.PaymentMethodTypeCard)}),
		CustomerUpdate:            customerUpdateParams,
		Mode:                      stripe.String(string(stripe.CheckoutSessionModeSubscription)),
		SuccessURL:                stripe.String(c.config.StripeAppUrl + "/payment/success?sessionId={CHECKOUT_SESSION_ID}"),
		CancelURL:                 stripe.String(c.config.StripeAppUrl + "/teams/" + team.Slug + "/settings/billing"),
		LineItems:                 lineParams,
		SubscriptionData:          subscriptionParams,
	}
	return c.txClient.V1CheckoutSessions.Create(ctx, sessionParams)
}

// CreatePointsCheckoutSession creates a Stripe Checkout session in "payment" mode for a one-time points purchase.
// The webhook reads the session's metadata to grant the points. The payment gets the same
// metadata for reports, and Stripe copies it to the charge.
func (c *StripeClient) CreatePointsCheckoutSession(ctx context.Context, customerID, userID string, pointsAmount int64, priceID string) (*stripe.CheckoutSession, error) {
	metadata := map[string]string{
		models.StripeMetadataPurchaseType: models.StripePurchaseTypePoints,
		models.StripeMetadataUserID:       userID,
		models.StripeMetadataPointsAmount: fmt.Sprintf("%d", pointsAmount),
	}
	sessionParams := &stripe.CheckoutSessionCreateParams{
		Customer:                  stripe.String(customerID),
		AllowedPaymentMethodTypes: stripe.StringSlice([]string{string(stripe.PaymentMethodTypeCard)}),
		Mode:                      stripe.String(string(stripe.CheckoutSessionModePayment)),
		LineItems: []*stripe.CheckoutSessionCreateLineItemParams{
			{
				Price:    stripe.String(priceID),
				Quantity: stripe.Int64(1),
			},
		},
		Metadata: metadata,
		PaymentIntentData: &stripe.CheckoutSessionCreatePaymentIntentDataParams{
			Metadata: metadata,
		},
		SuccessURL: stripe.String(c.config.StripeAppUrl + "/payment/points-success?sessionId={CHECKOUT_SESSION_ID}"),
		CancelURL:  stripe.String(c.config.StripeAppUrl + "/account/settings/points"),
	}
	return c.txClient.V1CheckoutSessions.Create(ctx, sessionParams)
}

// CreatePortalConfiguration returns the ID of a portal configuration with our settings and the
// given plans. It reuses one made earlier with the same settings, because Stripe keeps every
// configuration and can't delete them. A changed plan or setting gets a new one.
func (c *StripeClient) CreatePortalConfiguration(ctx context.Context, input ...*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) (string, error) {
	prods := make([]*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams, 0, len(input))
	for _, i := range input {
		prods = append(prods, &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams{
			Product: i.Product,
			Prices:  i.Prices,
		})
	}
	config := &stripe.BillingPortalConfigurationCreateParams{
		BusinessProfile: &stripe.BillingPortalConfigurationCreateBusinessProfileParams{
			Headline: stripe.String("Manage your subscription"),
		},
		Features: &stripe.BillingPortalConfigurationCreateFeaturesParams{
			SubscriptionUpdate: portalSubscriptionUpdateParams(prods),
			SubscriptionCancel: &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionCancelParams{
				Enabled: stripe.Bool(true),
				Mode:    stripe.String("at_period_end"),
				CancellationReason: &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionCancelCancellationReasonParams{
					Enabled: stripe.Bool(true),
					Options: stripe.StringSlice([]string{
						"too_expensive",
						"missing_features",
						"switched_service",
						"unused",
						"other",
					}),
				},
			},
			// Lets customers pay an open invoice. A new card alone doesn't pay the
			// invoice of an unpaid subscription.
			InvoiceHistory: &stripe.BillingPortalConfigurationCreateFeaturesInvoiceHistoryParams{
				Enabled: stripe.Bool(true),
			},
			PaymentMethodUpdate: &stripe.BillingPortalConfigurationCreateFeaturesPaymentMethodUpdateParams{
				Enabled: stripe.Bool(true),
			},
		},
	}
	settingsHash := portalSettingsHash(config)
	// Stripe lists the newest first, so the one in use is normally on the first page.
	existing := c.client.V1BillingPortalConfigurations.List(ctx, &stripe.BillingPortalConfigurationListParams{
		ListParams: stripe.ListParams{Limit: stripe.Int64(100)},
		Active:     stripe.Bool(true),
	})
	for found, err := range existing.All(ctx) {
		if err != nil {
			return "", fmt.Errorf("list billing portal configurations: %w", err)
		}
		if found.Metadata[models.StripeMetadataSettingsHash] == settingsHash {
			return found.ID, nil
		}
	}

	config.AddMetadata(models.StripeMetadataSettingsHash, settingsHash)
	result, err := c.client.V1BillingPortalConfigurations.Create(ctx, config)
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", errors.New("failed to create billing portal configuration")
	}

	return result.ID, nil
}

// portalSettingsHash identifies the settings by what would be sent to Stripe.
func portalSettingsHash(config *stripe.BillingPortalConfigurationCreateParams) string {
	values := &form.Values{}
	form.AppendTo(values, config)
	sum := sha256.Sum256([]byte(values.Encode()))
	return hex.EncodeToString(sum[:])
}

// portalSubscriptionUpdateParams turns plan switching off when there are no
// plans to offer: Stripe rejects an enabled subscription_update without products.
//
// The price difference of a switch is invoiced at once, as for seats. Otherwise an upgrade
// would be paid with the next invoice, which can be months away on a yearly plan. A switch to
// a cheaper plan becomes a credit for later invoices, not a refund.
func portalSubscriptionUpdateParams(prods []*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) *stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateParams {
	if len(prods) == 0 {
		return &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateParams{
			Enabled: stripe.Bool(false),
		}
	}
	return &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateParams{
		Enabled:               stripe.Bool(true),
		ProrationBehavior:     stripe.String("always_invoice"),
		DefaultAllowedUpdates: stripe.StringSlice([]string{"price", "promotion_code"}),
		Products:              prods,
	}
}

func (c *StripeClient) CreateBillingPortalSession(ctx context.Context, customerId string, configurationId string, retunrUrl string) (*stripe.BillingPortalSession, error) {
	params := &stripe.BillingPortalSessionCreateParams{
		Configuration: stripe.String(configurationId),
		Customer:      stripe.String(customerId),
		ReturnURL:     stripe.String(retunrUrl),
	}
	return c.client.V1BillingPortalSessions.Create(ctx, params)
}
