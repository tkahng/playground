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
	"github.com/stripe/stripe-go/v87/billingportal/configuration"
	bs "github.com/stripe/stripe-go/v87/billingportal/session"
	"github.com/stripe/stripe-go/v87/checkout/session"
	"github.com/stripe/stripe-go/v87/customer"
	"github.com/stripe/stripe-go/v87/form"
	"github.com/stripe/stripe-go/v87/price"
	"github.com/stripe/stripe-go/v87/product"
	"github.com/stripe/stripe-go/v87/subscription"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
)

type StripeClient struct {
	config *conf.StripeConfig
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
	stripe.Key = bld.ApiKey
	// Some calls are made inside a database transaction. Stripe's default of 80 seconds would
	// hold the connection for too long.
	httpClient := &http.Client{Timeout: 10 * time.Second}
	stripe.SetHTTPClient(httpClient)
	// The seat job retries by itself, and a person can try again. Stripe's own retries would
	// use up the job's time limit and hold the locks longer.
	txClient := stripe.NewClient(bld.ApiKey, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		HTTPClient:        httpClient,
		MaxNetworkRetries: stripe.Int64(0),
	})))
	return &StripeClient{
		config:   &bld,
		txClient: txClient,
	}
}

func (c *StripeClient) UpdateCustomer(customerId string, params *stripe.CustomerParams) (*stripe.Customer, error) {
	return customer.Update(customerId, params)
}

func (c *StripeClient) Config() *conf.StripeConfig {
	return c.config
}

func (c *StripeClient) CreateCustomer(ctx context.Context, email string, name *string, metadata *map[string]string) (*stripe.Customer, error) {
	params := &stripe.CustomerParams{
		Name:  name,
		Email: stripe.String(email),
	}
	params.Context = ctx
	if metadata != nil {
		params.Metadata = *metadata
	}
	return customer.New(params)
}

func (c *StripeClient) FindAllProducts() ([]*stripe.Product, error) {
	var data []*stripe.Product
	params := &stripe.ProductListParams{}
	list := product.List(params)
	for list.Next() {
		prod := list.Product()
		if prod != nil {
			data = append(data, prod)
		}
	}
	// Surface paging errors: callers treat this list as the full set of
	// products in Stripe, so a silently truncated list would be wrong.
	if err := list.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *StripeClient) FindAllPrices() ([]*stripe.Price, error) {
	var data []*stripe.Price
	params := &stripe.PriceListParams{}
	list := price.List(params)
	for list.Next() {
		prod := list.Price()
		if prod != nil {
			data = append(data, prod)
		}
	}
	if err := list.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *StripeClient) FindProductByStripeId(stripeId string) (*stripe.Product, error) {
	return product.Get(stripeId, nil)
}

func (c *StripeClient) FindPriceByStripeId(stripeId string) (*stripe.Price, error) {
	return price.Get(stripeId, nil)
}

// find stripe subscription by stripe id
func (c *StripeClient) FindSubscriptionByStripeId(stripeId string) (*stripe.Subscription, error) {
	params := &stripe.SubscriptionParams{}
	params.AddExpand("default_payment_method")
	return subscription.Get(stripeId, params)
}

// find stripe subscription by stripe id
func (c *StripeClient) FindCheckoutSessionByStripeId(stripeId string) (*stripe.CheckoutSession, error) {
	params := &stripe.CheckoutSessionParams{}
	return session.Get(stripeId, params)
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
// and Stripe copies it to each invoice, under parent.subscription_details.
func (c *StripeClient) CreateCheckoutSession(ctx context.Context, customerId, teamID, priceId string, quantity int64, trialDays *int64) (*stripe.CheckoutSession, error) {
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
		Metadata:        map[string]string{models.StripeMetadataTeamID: teamID},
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
func (c *StripeClient) CreatePortalConfiguration(input ...*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams) (string, error) {
	prods := []*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams{}
	for _, i := range input {
		prods = append(prods, &stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams{
			Product: i.Product,
			Prices:  i.Prices,
		})
	}
	config := &stripe.BillingPortalConfigurationParams{
		BusinessProfile: &stripe.BillingPortalConfigurationBusinessProfileParams{
			Headline: stripe.String("Manage your subscription"),
		},
		Features: &stripe.BillingPortalConfigurationFeaturesParams{
			SubscriptionUpdate: portalSubscriptionUpdateParams(prods),
			SubscriptionCancel: &stripe.BillingPortalConfigurationFeaturesSubscriptionCancelParams{
				Enabled: stripe.Bool(true),
				Mode:    stripe.String("at_period_end"),
				CancellationReason: &stripe.BillingPortalConfigurationFeaturesSubscriptionCancelCancellationReasonParams{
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
			InvoiceHistory: &stripe.BillingPortalConfigurationFeaturesInvoiceHistoryParams{
				Enabled: stripe.Bool(true),
			},
			PaymentMethodUpdate: &stripe.BillingPortalConfigurationFeaturesPaymentMethodUpdateParams{
				Enabled: stripe.Bool(true),
			},
		},
	}
	settingsHash := portalSettingsHash(config)
	// Stripe lists the newest first, so the one in use is normally on the first page.
	existing := configuration.List(&stripe.BillingPortalConfigurationListParams{
		ListParams: stripe.ListParams{Limit: stripe.Int64(100)},
		Active:     stripe.Bool(true),
	})
	for existing.Next() {
		if found := existing.BillingPortalConfiguration(); found.Metadata[models.StripeMetadataSettingsHash] == settingsHash {
			return found.ID, nil
		}
	}
	if err := existing.Err(); err != nil {
		return "", fmt.Errorf("list billing portal configurations: %w", err)
	}

	config.AddMetadata(models.StripeMetadataSettingsHash, settingsHash)
	result, err := configuration.New(config)
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", errors.New("failed to create billing portal configuration")
	}

	return result.ID, nil
}

// portalSettingsHash identifies the settings by what would be sent to Stripe.
func portalSettingsHash(config *stripe.BillingPortalConfigurationParams) string {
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
func portalSubscriptionUpdateParams(prods []*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams) *stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateParams {
	if len(prods) == 0 {
		return &stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateParams{
			Enabled: stripe.Bool(false),
		}
	}
	return &stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateParams{
		Enabled:               stripe.Bool(true),
		ProrationBehavior:     stripe.String("always_invoice"),
		DefaultAllowedUpdates: stripe.StringSlice([]string{"price", "promotion_code"}),
		Products:              prods,
	}
}

func (c *StripeClient) CreateBillingPortalSession(customerId string, configurationId string, retunrUrl string) (*stripe.BillingPortalSession, error) {
	params := &stripe.BillingPortalSessionParams{
		Configuration: stripe.String(configurationId),
		Customer:      stripe.String(customerId),
		ReturnURL:     stripe.String(retunrUrl),
	}
	return bs.New(params)
}
