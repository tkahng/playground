package apis_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v82"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
)

func TestApi_TeamActiveSubscription_OptionalDates(t *testing.T) {
	test.SkipIfShort(t)
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		owner := CreateTeamAndOwner(t, testApi.App)
		payment, ok := testApi.App.Payment().(*services.StripeService)
		require.True(t, ok)
		customer, err := payment.FindCustomerByTeamId(ctx, owner.Team.ID)
		require.NoError(t, err)
		require.NotNil(t, customer)

		now := time.Now().Truncate(time.Second)
		past, future := now.Add(-24*time.Hour), now.Add(7*24*time.Hour)
		optionalDates := []string{"ended_at", "cancel_at", "canceled_at", "trial_start", "trial_end"}

		// The steps update the same subscription, so each one also has to clear
		// the dates left by the previous one.
		steps := []struct {
			name       string
			status     stripe.SubscriptionStatus
			change     func(sub *stripe.Subscription)
			want       map[string]time.Time
			wantHidden bool
		}{
			{
				name:   "trialing",
				status: stripe.SubscriptionStatusTrialing,
				change: func(sub *stripe.Subscription) {
					sub.TrialStart, sub.TrialEnd = past.Unix(), future.Unix()
				},
				want: map[string]time.Time{"trial_start": past, "trial_end": future},
			},
			{
				name:   "trial over but status not updated yet",
				status: stripe.SubscriptionStatusTrialing,
				change: func(sub *stripe.Subscription) {
					sub.TrialStart, sub.TrialEnd = past.Unix(), past.Unix()
				},
				wantHidden: true,
			},
			{name: "active", status: stripe.SubscriptionStatusActive},
			{
				name:   "cancelled",
				status: stripe.SubscriptionStatusActive,
				change: func(sub *stripe.Subscription) {
					sub.CancelAtPeriodEnd = true
					sub.CancelAt, sub.CanceledAt = future.Unix(), now.Unix()
				},
				want: map[string]time.Time{"cancel_at": future, "canceled_at": now},
			},
			{name: "cancellation undone", status: stripe.SubscriptionStatusActive},
		}
		for _, step := range steps {
			sub := &stripe.Subscription{
				ID:       "sub_dates",
				Customer: &stripe.Customer{ID: customer.ID},
				Status:   step.status,
				Metadata: map[string]string{},
				Created:  past.Unix(),
				Items: &stripe.SubscriptionItemList{Data: []*stripe.SubscriptionItem{{
					ID:                 "item_dates",
					Price:              &stripe.Price{ID: "price_pro_month_usd_5000"},
					Quantity:           1,
					CurrentPeriodStart: past.Unix(),
					CurrentPeriodEnd:   future.Unix(),
				}}},
			}
			if step.change != nil {
				step.change(sub)
			}
			require.NoError(t, payment.UpsertSubscriptionFromStripe(ctx, sub), step.name)

			resp := testApi.TestApi.Get(
				fmt.Sprintf("/teams/%s/subscriptions/active", owner.Team.ID),
				core.CreateTokenHeader(t, testApi.App, owner.User.Email),
			)
			if step.wantHidden {
				assert.NotContains(t, resp.Body.String(), sub.ID, step.name)
				continue
			}
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			var body map[string]any
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))

			assertDate := func(field string, want time.Time) {
				value, ok := body[field].(string)
				if !assert.True(t, ok, "%s: %s is %v", step.name, field, body[field]) {
					return
				}
				got, err := time.Parse(time.RFC3339Nano, value)
				require.NoError(t, err)
				assert.True(t, want.Equal(got), "%s: %s is %s, want %s", step.name, field, got, want)
			}
			assertDate("created", past)
			assertDate("current_period_start", past)
			assertDate("current_period_end", future)
			for _, field := range optionalDates {
				if want, ok := step.want[field]; ok {
					assertDate(field, want)
					continue
				}
				value, present := body[field]
				assert.True(t, present, "%s: %s is missing", step.name, field)
				assert.Nil(t, value, "%s: %s should be null", step.name, field)
			}
		}

		stored, err := testApi.App.Adapter().Subscription().ListSubscriptions(ctx, &stores.StripeSubscriptionListFilter{Ids: []string{"sub_dates"}})
		require.NoError(t, err)
		require.Len(t, stored, 1)
		assert.Nil(t, stored[0].CancelAt)
		assert.Nil(t, stored[0].CanceledAt)
	})
}
