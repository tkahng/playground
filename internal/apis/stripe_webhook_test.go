package apis_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

const testWebhookSecret = "whsec_test_secret_for_unit_tests"

// signWebhook builds a Stripe-Signature header value using the real
// HMAC-SHA256 scheme that webhook.ConstructEvent verifies.
func signWebhook(t testing.TB, payload []byte, secret string) string {
	t.Helper()
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.%s", ts, payload)
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("t=%d,v1=%s", ts, sig)
}

// stripeEvent encodes a minimal but valid Stripe event envelope.
func stripeEvent(t testing.TB, eventType stripe.EventType, data any) []byte {
	t.Helper()
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	event := map[string]any{
		"id":          "evt_test_" + uuid.New().String(),
		"object":      "event",
		"api_version": stripe.APIVersion,
		"type":        string(eventType),
		"data":        map[string]any{"object": data, "raw": json.RawMessage(raw)},
	}
	b, err := json.Marshal(event)
	require.NoError(t, err)
	return b
}

func setupWebhookTestApi(t testing.TB, ctx context.Context, db database.Dbx) *apis.TestApi {
	t.Helper()
	testApi := apis.SetupApi(t, ctx, db)
	testApi.Cfg.Webhook = testWebhookSecret
	return testApi
}

// --- signature validation ---

func TestStripeWebhook_MissingSignature_Returns400(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		sc := &apis.ApiScenario{
			Name:            "missing Stripe-Signature header returns 400",
			Method:          http.MethodPost,
			URL:             "/stripe/webhook",
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{"Missing signature header"},
			TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Body = bytes.NewReader([]byte(`{}`))
			},
		}
		sc.Test(t)
	})
}

func TestStripeWebhook_InvalidSignature_Returns400(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		payload := []byte(`{"id":"evt_1","type":"product.created","data":{"object":{}}}`)

		sc := &apis.ApiScenario{
			Name:            "wrong signature returns 400",
			Method:          http.MethodPost,
			URL:             "/stripe/webhook",
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{"no valid signature"},
			TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Headers = []string{"Stripe-Signature: t=1,v1=invalidsig"}
				sc.Body = bytes.NewReader(payload)
			},
		}
		sc.Test(t)
	})
}

// --- unknown event type ---

func TestStripeWebhook_UnknownEventType_Returns204(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		payload := stripeEvent(t, "unknown.event.type", map[string]any{})
		sig := signWebhook(t, payload, testWebhookSecret)

		sc := &apis.ApiScenario{
			Name:           "unknown event type is gracefully ignored",
			Method:         http.MethodPost,
			URL:            "/stripe/webhook",
			ExpectedStatus: http.StatusNoContent,
			TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Headers = []string{"Stripe-Signature: " + sig}
				sc.Body = bytes.NewReader(payload)
			},
		}
		sc.Test(t)
	})
}

// --- checkout.session.completed / payment mode ---

// TestStripeWebhook_PurchaseType_Missing_Returns204 verifies that a
// payment-mode session with no purchase_type key in metadata is silently
// accepted — this is the ok-check fix.
func TestStripeWebhook_PurchaseType_Missing_Returns204(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		cs := stripe.CheckoutSession{
			ID:       "cs_test_missing",
			Mode:     stripe.CheckoutSessionModePayment,
			Metadata: map[string]string{}, // no purchase_type key
		}
		payload := stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, cs)
		sig := signWebhook(t, payload, testWebhookSecret)

		sc := &apis.ApiScenario{
			Name:           "missing purchase_type key is silently accepted",
			Method:         http.MethodPost,
			URL:            "/stripe/webhook",
			ExpectedStatus: http.StatusNoContent,
			TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Headers = []string{"Stripe-Signature: " + sig}
				sc.Body = bytes.NewReader(payload)
			},
		}
		sc.Test(t)
	})
}

// TestStripeWebhook_PurchaseType_WrongValue_Returns204 verifies that a
// non-"points" purchase_type is silently accepted (no error).
func TestStripeWebhook_PurchaseType_WrongValue_Returns204(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		cs := stripe.CheckoutSession{
			ID:   "cs_test_wrong_type",
			Mode: stripe.CheckoutSessionModePayment,
			Metadata: map[string]string{
				"purchase_type": "credits", // not "points"
			},
		}
		payload := stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, cs)
		sig := signWebhook(t, payload, testWebhookSecret)

		sc := &apis.ApiScenario{
			Name:           "unrecognised purchase_type is silently accepted",
			Method:         http.MethodPost,
			URL:            "/stripe/webhook",
			ExpectedStatus: http.StatusNoContent,
			TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Headers = []string{"Stripe-Signature: " + sig}
				sc.Body = bytes.NewReader(payload)
			},
		}
		sc.Test(t)
	})
}

// TestStripeWebhook_PointsPurchase_FulfillsWallet verifies the full
// purchase_type=points path: a valid checkout session credits the user's wallet.
func TestStripeWebhook_PointsPurchase_FulfillsWallet(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		owner := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())

		pointsAmount := int64(500)
		cs := stripe.CheckoutSession{
			ID:            "cs_test_points_" + uuid.New().String(),
			Mode:          stripe.CheckoutSessionModePayment,
			PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid,
			Metadata: map[string]string{
				"purchase_type": "points",
				"user_id":       owner.User.ID.String(),
				"points_amount": strconv.FormatInt(pointsAmount, 10),
			},
		}
		payload := stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, cs)
		sig := signWebhook(t, payload, testWebhookSecret)

		sc := &apis.ApiScenario{
			Name:           "purchase_type=points fulfills the user wallet",
			Method:         http.MethodPost,
			URL:            "/stripe/webhook",
			ExpectedStatus: http.StatusNoContent,
			TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
			BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
				sc.Headers = []string{"Stripe-Signature: " + sig}
				sc.Body = bytes.NewReader(payload)
			},
			AfterTestFunc: func(t testing.TB, app *core.BaseApp, _ *apis.ApiScenario, _ *httptest.ResponseRecorder) {
				balance, err := app.Ledger().GetUserBalance(context.Background(), owner.User.ID)
				require.NoError(t, err)
				assert.Equal(t, pointsAmount, balance,
					"wallet balance should equal the purchased points amount")
			},
		}
		sc.Test(t)
	})
}

// TestStripeWebhook_PointsPurchase_Idempotent verifies that replaying the same
// checkout session does not double-credit the wallet.
func TestStripeWebhook_PointsPurchase_Idempotent(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		owner := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())

		pointsAmount := int64(100)
		cs := stripe.CheckoutSession{
			ID:            "cs_test_idempotent_" + uuid.New().String(),
			Mode:          stripe.CheckoutSessionModePayment,
			PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid,
			Metadata: map[string]string{
				"purchase_type": "points",
				"user_id":       owner.User.ID.String(),
				"points_amount": strconv.FormatInt(pointsAmount, 10),
			},
		}

		send := func() {
			payload := stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, cs)
			sig := signWebhook(t, payload, testWebhookSecret)
			sc := &apis.ApiScenario{
				Name:           "replay",
				Method:         http.MethodPost,
				URL:            "/stripe/webhook",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
				BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
					sc.Headers = []string{"Stripe-Signature: " + sig}
					sc.Body = bytes.NewReader(payload)
				},
			}
			sc.Test(t)
		}

		send()
		send() // replay — must not double-credit

		balance, err := testApi.App.Ledger().GetUserBalance(context.Background(), owner.User.ID)
		require.NoError(t, err)
		assert.Equal(t, pointsAmount, balance,
			"replaying the same session must not double-credit the wallet")
	})
}

// pointsCheckoutSession builds a payment-mode points session for a user.
func pointsCheckoutSession(userID uuid.UUID, points int64, status stripe.CheckoutSessionPaymentStatus) stripe.CheckoutSession {
	return stripe.CheckoutSession{
		ID:            "cs_test_points_" + uuid.New().String(),
		Mode:          stripe.CheckoutSessionModePayment,
		PaymentStatus: status,
		Metadata: map[string]string{
			"purchase_type": "points",
			"user_id":       userID.String(),
			"points_amount": strconv.FormatInt(points, 10),
		},
	}
}

// deliverWebhook signs and posts a payload and returns the response status code.
func deliverWebhook(t testing.TB, testApi *apis.TestApi, payload []byte) int {
	t.Helper()
	return postWebhook(t, testApi, payload).Code
}

// postWebhook signs and posts a payload and returns the whole response.
func postWebhook(t testing.TB, testApi *apis.TestApi, payload []byte) *httptest.ResponseRecorder {
	t.Helper()
	sig := signWebhook(t, payload, testWebhookSecret)
	return testApi.TestApi.Do(http.MethodPost, "/stripe/webhook", "Stripe-Signature: "+sig, bytes.NewReader(payload))
}

func TestStripeWebhook_PointsPurchase_PaymentStatus(t *testing.T) {
	t.Parallel()
	const (
		completed = stripe.EventTypeCheckoutSessionCompleted
		succeeded = stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded
		failed    = stripe.EventTypeCheckoutSessionAsyncPaymentFailed

		paid   = stripe.CheckoutSessionPaymentStatusPaid
		unpaid = stripe.CheckoutSessionPaymentStatusUnpaid
		free   = stripe.CheckoutSessionPaymentStatusNoPaymentRequired
	)
	type delivery struct {
		event  stripe.EventType
		status stripe.CheckoutSessionPaymentStatus
	}
	tests := []struct {
		name       string
		deliveries []delivery
		want       int64
	}{
		{"completed and paid grants", []delivery{{completed, paid}}, 500},
		{"completed with no payment required grants", []delivery{{completed, free}}, 500},
		{"completed but unpaid grants nothing", []delivery{{completed, unpaid}}, 0},
		{"completed without a payment status grants nothing", []delivery{{completed, ""}}, 0},
		{"async payment succeeded grants", []delivery{{completed, unpaid}, {succeeded, paid}}, 500},
		{"async payment succeeded twice grants once", []delivery{{completed, unpaid}, {succeeded, paid}, {succeeded, paid}}, 500},
		{"async payment failed grants nothing", []delivery{{completed, unpaid}, {failed, unpaid}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				userID := uuid.New()
				cs := pointsCheckoutSession(userID, 500, "")
				for _, d := range tt.deliveries {
					cs.PaymentStatus = d.status
					code := deliverWebhook(t, testApi, stripeEvent(t, d.event, cs))
					require.Equal(t, http.StatusNoContent, code, "%s should return success", d.event)
				}
				balance, err := testApi.App.Ledger().GetUserBalance(ctx, userID)
				require.NoError(t, err)
				assert.Equal(t, tt.want, balance)
			})
		})
	}
}

// deliverConcurrently posts both payloads at once. It holds the issuance account
// lock until both deliveries are blocked in the database, so each has passed its
// duplicate check before either can commit.
func deliverConcurrently(t *testing.T, ctx context.Context, db database.Dbx, testApi *apis.TestApi, payloads [2][]byte) [2]int {
	t.Helper()
	gate, err := db.BeginTx(ctx)
	require.NoError(t, err)
	//nolint:errcheck
	defer gate.Rollback(ctx)
	_, err = gate.Exec(ctx, "SELECT id FROM ledger.accounts WHERE code = $1 FOR UPDATE", models.SystemAccountPointsIssuance)
	require.NoError(t, err)

	var codes [2]int
	var wg sync.WaitGroup
	for i, payload := range payloads {
		wg.Go(func() {
			codes[i] = deliverWebhook(t, testApi, payload)
		})
	}
	bothBlocked := assert.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		return err == nil && waiting == 2
	}, 10*time.Second, 10*time.Millisecond, "both deliveries should be blocked")
	require.NoError(t, gate.Rollback(ctx))
	wg.Wait()
	require.True(t, bothBlocked)
	return codes
}

func TestStripeWebhook_PointsPurchase_ConcurrentDeliveries(t *testing.T) {
	t.Parallel()
	const paid = stripe.CheckoutSessionPaymentStatusPaid
	completed := stripe.EventTypeCheckoutSessionCompleted

	tests := []struct {
		name         string
		walletExists bool
		sameSession  bool
		want         int64
	}{
		{"same event, existing wallet", true, true, 100},
		{"same event, new wallet", false, true, 100},
		{"different sessions, new wallet", false, false, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				userID := uuid.New()
				if tt.walletExists {
					_, err := testApi.App.Ledger().GetOrCreateUserWallet(ctx, userID)
					require.NoError(t, err)
				}
				first := stripeEvent(t, completed, pointsCheckoutSession(userID, 100, paid))
				second := first
				if !tt.sameSession {
					second = stripeEvent(t, completed, pointsCheckoutSession(userID, 100, paid))
				}

				codes := deliverConcurrently(t, ctx, db, testApi, [2][]byte{first, second})

				assert.Equal(t, [2]int{http.StatusNoContent, http.StatusNoContent}, codes)
				balance, err := testApi.App.Ledger().GetUserBalance(ctx, userID)
				require.NoError(t, err)
				assert.Equal(t, tt.want, balance)
			})
		})
	}
}

// TestStripeWebhook_SubscriptionMode_IgnoresPaymentStatus verifies that the points
// payment check does not apply to subscription sessions.
func TestStripeWebhook_SubscriptionMode_IgnoresPaymentStatus(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		owner := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
		customer, err := testApi.App.Adapter().Customer().FindCustomer(ctx, &stores.StripeCustomerFilter{UserIds: []uuid.UUID{owner.User.ID}})
		require.NoError(t, err)
		require.NotNil(t, customer)

		var lookups []string
		core.ExtractTestPaymentClient(t, testApi.App).FindSubscriptionByStripeIdFunc = func(id string) (*stripe.Subscription, error) {
			lookups = append(lookups, id)
			return nil, nil
		}
		cs := stripe.CheckoutSession{
			ID:            "cs_test_subscription",
			Mode:          stripe.CheckoutSessionModeSubscription,
			PaymentStatus: stripe.CheckoutSessionPaymentStatusUnpaid,
			Customer:      &stripe.Customer{ID: customer.ID},
			Subscription:  &stripe.Subscription{ID: "sub_test"},
		}

		// The stubbed lookup finds nothing, so the upsert is attempted and fails.
		code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, cs))
		assert.Equal(t, http.StatusInternalServerError, code)
		assert.Equal(t, []string{"sub_test"}, lookups)

		// Async payment events are still ignored for subscriptions.
		for _, event := range []stripe.EventType{
			stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded,
			stripe.EventTypeCheckoutSessionAsyncPaymentFailed,
		} {
			assert.Equal(t, http.StatusNoContent, deliverWebhook(t, testApi, stripeEvent(t, event, cs)))
		}
		assert.Len(t, lookups, 1)
	})
}

func TestStripeWebhook_PlanCheckout_UpdatesSeats(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		owner := CreateTeamAndOwner(t, testApi.App)
		customer, err := testApi.App.Payment().FindCustomerByTeamId(ctx, owner.Team.ID)
		require.NoError(t, err)
		sub := stubSubscription(t, testApi, customer.ID, "price_pro_month_usd_5000", "prod_pro")
		// Joins while the checkout for one seat is open.
		CreateTeamMember(t, testApi.App, &owner.Team)

		require.Equal(t, http.StatusNoContent, deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, stripe.CheckoutSession{
			ID:           "cs_test_plan",
			Mode:         stripe.CheckoutSessionModeSubscription,
			Customer:     &stripe.Customer{ID: customer.ID},
			Subscription: &stripe.Subscription{ID: sub.ID},
		})))

		client := core.ExtractTestPaymentClient(t, testApi.App)
		assert.Empty(t, client.SubscriptionItems, "stripe is called by the job, not by the webhook")
		runTeamSeatsJobs(t, testApi.App)
		items := client.SubscriptionItems
		require.Len(t, items, 1)
		assert.Equal(t, "si_1", items[0].ID)
		assert.Equal(t, int64(2), items[0].Quantity)
	})
}

func TestStripeWebhook_SubscriptionEvent_SavesMissingPriceAndProductFirst(t *testing.T) {
	t.Parallel()
	for _, productExists := range []bool{false, true} {
		t.Run(fmt.Sprintf("product exists: %t", productExists), func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				catalog := stubStripeCatalog(t, testApi.App)
				catalog.addProduct("prod_1", "prod_1", true)
				catalog.addPrice("price_1", "prod_1", true)
				if productExists {
					seedCatalog(t, testApi.App, "prod_1", nil)
				}
				customerID := webhookCustomer(t, ctx, testApi)
				sub := stubSubscription(t, testApi, customerID, "price_1", "prod_1")

				code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCustomerSubscriptionCreated, sub))

				require.Equal(t, http.StatusNoContent, code)
				require.NotNil(t, findProduct(t, testApi.App, "prod_1"))
				require.NotNil(t, findPrice(t, testApi.App, "price_1"))
				saved, err := testApi.App.Adapter().Subscription().FindSubscriptionsWithPriceProductByIds(ctx, sub.ID)
				require.NoError(t, err)
				require.Len(t, saved, 1)
				require.NotNil(t, saved[0])
				assert.Equal(t, "price_1", saved[0].PriceID)
			})
		})
	}
}

func TestStripeWebhook_SubscriptionEvent_MissingPriceLookupFails_Returns500(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		stubStripeCatalog(t, testApi.App)
		sub := stubSubscription(t, testApi, webhookCustomer(t, ctx, testApi), "price_1", "prod_1")

		code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCustomerSubscriptionCreated, sub))

		assert.Equal(t, http.StatusInternalServerError, code)
	})
}

func TestStripeWebhook_DatabaseError_Returns500(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		catalog := stubStripeCatalog(t, testApi.App)
		catalog.addProduct("prod_1", "prod_1", true)
		catalog.addPrice("price_1", "prod_1", true)
		seedCatalog(t, testApi.App, "prod_1", map[string]bool{"price_1": true})
		sub := stubSubscription(t, testApi, webhookCustomer(t, ctx, testApi), "price_1", "prod_1")

		dbErr := errors.New("internal detail")
		adapter := core.ExtractAdapterDecorator(t, testApi.App)
		adapter.ProductFunc.UpsertProductFunc = func(context.Context, *models.StripeProduct) error { return dbErr }
		adapter.PriceFunc.UpsertPriceFunc = func(context.Context, *models.StripePrice) error { return dbErr }
		adapter.SubscriptionFunc.UpsertSubscriptionFunc = func(context.Context, *models.StripeSubscription) error { return dbErr }
		adapter.RunInTxCtxFunc = func(context.Context, func(context.Context) error) error { return dbErr }

		for event, data := range map[stripe.EventType]any{
			stripe.EventTypeProductUpdated:              productPayload("prod_1", "prod_1", true),
			stripe.EventTypePriceUpdated:                pricePayload("price_1", "prod_1", true),
			stripe.EventTypeCustomerSubscriptionUpdated: sub,
			stripe.EventTypeCheckoutSessionCompleted:    pointsCheckoutSession(uuid.New(), 100, stripe.CheckoutSessionPaymentStatusPaid),
		} {
			resp := postWebhook(t, testApi, stripeEvent(t, event, data))
			assert.Equal(t, http.StatusInternalServerError, resp.Code, event)
			assert.NotContains(t, resp.Body.String(), "internal detail", event)
		}
	})
}

func TestStripeWebhook_BadRequests_Return400(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		noUser := pointsCheckoutSession(uuid.New(), 100, stripe.CheckoutSessionPaymentStatusPaid)
		noUser.Metadata["user_id"] = "not-a-uuid"
		noPoints := pointsCheckoutSession(uuid.New(), 0, stripe.CheckoutSessionPaymentStatusPaid)

		assert.Equal(t, http.StatusBadRequest, deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCheckoutSessionCompleted, noUser)))
		assert.Equal(t, http.StatusBadRequest, deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded, noPoints)))
		unreadable := map[string]any{"id": "prod_1", "active": "not a bool"}
		assert.Equal(t, http.StatusBadRequest, deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeProductUpdated, unreadable)))
	})
}

// webhookCustomer creates a user and returns its Stripe customer ID.
func webhookCustomer(t testing.TB, ctx context.Context, testApi *apis.TestApi) string {
	t.Helper()
	owner := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
	customer, err := testApi.App.Payment().FindCustomerByUserId(ctx, owner.User.ID)
	require.NoError(t, err)
	require.NotNil(t, customer)
	return customer.ID
}

// stubSubscription returns a subscription that the test payment client also serves.
func stubSubscription(t testing.TB, testApi *apis.TestApi, customerID, priceID, productID string) *stripe.Subscription {
	t.Helper()
	now := time.Now()
	sub := &stripe.Subscription{
		ID:       "sub_1",
		Customer: &stripe.Customer{ID: customerID},
		Status:   stripe.SubscriptionStatusActive,
		Created:  now.Unix(),
		Metadata: map[string]string{},
		Items: &stripe.SubscriptionItemList{Data: []*stripe.SubscriptionItem{{
			ID:                 "si_1",
			Price:              &stripe.Price{ID: priceID, Product: &stripe.Product{ID: productID}},
			Quantity:           1,
			CurrentPeriodStart: now.Unix(),
			CurrentPeriodEnd:   now.AddDate(0, 1, 0).Unix(),
		}}},
	}
	core.ExtractTestPaymentClient(t, testApi.App).FindSubscriptionByStripeIdFunc = func(string) (*stripe.Subscription, error) {
		return sub, nil
	}
	return sub
}
