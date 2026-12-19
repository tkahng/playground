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
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/test"
)

func TestApi_TeamActiveSubscription_OptionalDates(t *testing.T) {
	test.SkipIfShort(t)
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		owner := CreateTeamAndOwner(t, testApi.App)
		customer, err := testApi.App.Payment().FindCustomerByTeamId(ctx, owner.Team.ID)
		require.NoError(t, err)
		require.NotNil(t, customer)
		sub := stubSubscription(t, testApi, customer.ID, services.ProMonthlyPrice.ID, services.ProProduct.ID)

		// Returns the dates in the response after saving the subscription from Stripe.
		save := func() map[string]any {
			require.NoError(t, testApi.App.Payment().UpsertSubscriptionByIds(ctx, customer.ID, sub.ID))
			resp := testApi.TestApi.Get(
				fmt.Sprintf("/teams/%s/subscriptions/active", owner.Team.ID),
				core.CreateTokenHeader(t, testApi.App, owner.User.Email),
			)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			var body map[string]any
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
			return body
		}

		// Different dates, so that a mixed up field is noticed.
		dates := map[string]*int64{
			"ended_at":    &sub.EndedAt,
			"cancel_at":   &sub.CancelAt,
			"canceled_at": &sub.CanceledAt,
			"trial_start": &sub.TrialStart,
			"trial_end":   &sub.TrialEnd,
		}
		next := time.Now().Unix()
		for _, date := range dates {
			next += 3600
			*date = next
		}
		body := save()
		for field, date := range dates {
			value, ok := body[field].(string)
			require.True(t, ok, "%s is %v", field, body[field])
			got, err := time.Parse(time.RFC3339Nano, value)
			require.NoError(t, err)
			assert.Equal(t, *date, got.Unix(), field)
		}

		// Stripe uses 0 for a date that isn't set, which has to clear the saved date.
		for _, date := range dates {
			*date = 0
		}
		body = save()
		for field := range dates {
			value, present := body[field]
			assert.True(t, present, "%s is missing", field)
			assert.Nil(t, value, field)
		}
	})
}

func TestApi_TeamActiveSubscription_ReturnsUnpaidSubscription(t *testing.T) {
	test.SkipIfShort(t)
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		owner := CreateTeamAndOwner(t, testApi.App)
		CreateTeamSubscription(t, testApi.App, owner, core.SubscriptionWithStatus(models.StripeSubscriptionStatusUnpaid))

		resp := testApi.TestApi.Get(
			fmt.Sprintf("/teams/%s/subscriptions/active", owner.Team.ID),
			core.CreateTokenHeader(t, testApi.App, owner.User.Email),
		)

		assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Contains(t, resp.Body.String(), `"status":"unpaid"`)
	})
}

func TestApi_UserActiveSubscription_ReturnsUnpaidSubscription(t *testing.T) {
	test.SkipIfShort(t)
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow()).User
		customer, err := testApi.App.Payment().FindCustomerByUserId(ctx, user.ID)
		require.NoError(t, err)
		require.NotNil(t, customer)
		sub := stubSubscription(t, testApi, customer.ID, services.ProMonthlyPrice.ID, services.ProProduct.ID)
		sub.Status = stripe.SubscriptionStatusUnpaid
		require.NoError(t, testApi.App.Payment().UpsertSubscriptionByIds(ctx, customer.ID, sub.ID))

		resp := testApi.TestApi.Get("/subscriptions/active", core.CreateTokenHeader(t, testApi.App, user.Email))

		assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Contains(t, resp.Body.String(), `"status":"unpaid"`)
	})
}
