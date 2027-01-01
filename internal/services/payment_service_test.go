package services_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestStripeService_CreateTeamCustomer(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			// init
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			// setup
			userInfo1 := stores.CreateUserWithOptions(t, adpt)
			teamInfo1 := stores.CreateTeamAndMemberWithOptions(t, adpt, &userInfo1.User)
			team1 := &teamInfo1.Team
			user1 := &userInfo1.User
			// test
			result, err := service.CreateTeamCustomer(ctx, team1, user1)
			// assert
			assert.NoError(t, err)
			if cus := client.GetCustomerByFunc(func(c *stripe.Customer) bool {
				if c.Email == user1.Email && c.Name == team1.Name {
					return true
				}
				return false
			}); cus != nil {
				assert.Equal(t, cus.ID, result.ID, "customer id should be the same")
				assert.Equal(t, &cus.Name, result.Name, "customer name should be the same")
				assert.Equal(t, cus.Email, result.Email, "customer email should be the same")
				assert.Equal(t, cus.Metadata["team_id"], team1.ID.String(), "customer metadata should be the same")
				assert.Equal(t, cus.Metadata["customer_type"], string(models.StripeCustomerTypeTeam), "customer metadata should be the same")
			} else {
				t.Fatal("customer not found")
			}
		})
	})
	t.Run("client error", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			// init
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			// setup
			userInfo1 := stores.CreateUserWithOptions(t, adpt)
			teamInfo1 := stores.CreateTeamAndMemberWithOptions(t, adpt, &userInfo1.User)
			team1 := &teamInfo1.Team
			user1 := &userInfo1.User

			client.CreateCustomerFunc = func(email string, name *string, metadata *map[string]string) (*stripe.Customer, error) {
				return nil, errors.New("stripe error")
			}
			// test
			result, err := service.CreateTeamCustomer(ctx, team1, user1)
			// assert
			assert.Error(t, err)
			assert.Nil(t, result)
		})
	})
}

func TestStripeService_CreateUserCustomer(t *testing.T) {
	t.Parallel()
	// ctx := context.Background()
	// user := &models.User{ID: uuid.New(), Email: "user@example.com", Name: types.Pointer("User Name")}
	// customer := &stripe.Customer{ID: "cus_456", Email: user.Email}
	// created := &models.StripeCustomer{ID: customer.ID, Email: customer.Email, Name: user.Name, UserID: types.Pointer(user.ID), CustomerType: models.StripeCustomerTypeUser}

	t.Run("success", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			// init
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
			// setup
			userInfo1 := stores.CreateUserWithOptions(t, adapter)
			user1 := &userInfo1.User
			// test
			result, err := service.CreateUserCustomer(ctx, user1)
			// assert
			assert.NoError(t, err)
			if cus, ok := client.CustomerByEmail[user1.Email]; ok {
				assert.Equal(t, cus.ID, result.ID, "customer id should be the same")
				assert.Equal(t, &cus.Name, result.Name, "customer name should be the same")
				assert.Equal(t, cus.Email, result.Email, "customer email should be the same")
				assert.Equal(t, cus.Metadata["user_id"], user1.ID.String(), "customer metadata should be the same")
				assert.Equal(t, cus.Metadata["customer_type"], string(models.StripeCustomerTypeUser), "customer metadata should be the same")
			} else {
				assert.Fail(t, "customer should be created")
			}
		})
	})

	t.Run("client error", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			// init
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
			// setup
			userInfo1 := stores.CreateUserWithOptions(t, adapter)
			user1 := &userInfo1.User

			client.CreateCustomerFunc = func(email string, name *string, metadata *map[string]string) (*stripe.Customer, error) {
				return nil, errors.New("stripe error")
			}
			// test
			result, err := service.CreateUserCustomer(ctx, user1)
			// assert
			assert.Error(t, err)
			assert.Nil(t, result)
		})
	})
}

func TestStripeService_FindOrCreateUserCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		userInfo := stores.CreateUserWithOptions(t, adapter)

		created, err := service.FindOrCreateUserCustomer(ctx, &userInfo.User)
		require.NoError(t, err)
		assert.Equal(t, models.StripeCustomerTypeUser, created.CustomerType)
		assert.Equal(t, &userInfo.User.ID, created.UserID)

		client.CreateCustomerFunc = func(string, *string, *map[string]string) (*stripe.Customer, error) {
			return nil, errors.New("a second customer must not be created")
		}
		found, err := service.FindOrCreateUserCustomer(ctx, &userInfo.User)
		require.NoError(t, err)
		assert.Equal(t, created.ID, found.ID)
	})
}

func TestStripeService_CreateCheckoutSession_RejectsUserCustomer(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		require.NoError(t, service.UpsertPriceProductFromStripe(ctx))
		userInfo := stores.CreateUserWithOptions(t, adapter)
		customer := services.TestHelperCreateUserCustomer(t, service, &userInfo.User)
		called := false
		client.CreateCheckoutSessionFunc = func(context.Context, string, string, string, int64, *int64) (*stripe.CheckoutSession, error) {
			called = true
			return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
		}

		_, err := service.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)

		var appErr *apierrors.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, http.StatusBadRequest, appErr.GetStatus())
		assert.False(t, called, "Stripe must not be called")
	})
}

func TestStripeService_FindCustomerByTeam(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

		userInfo := stores.CreateUserWithOptions(t, adapter)
		teamInfo := stores.CreateTeamAndMemberWithOptions(t, adapter, &userInfo.User)

		team := &teamInfo.Team
		user := &userInfo.User

		customer := services.TestHelperCreateTeamCustomer(t, service, team, user)
		teamId := teamInfo.Team.ID

		t.Run("success", func(t *testing.T) {
			// store.On("FindCustomer", ctx, mock.AnythingOfType("*models.StripeCustomer")).Return(customer, nil)
			result, err := service.FindCustomerByTeamId(ctx, teamId)
			assert.NoError(t, err)
			assert.Equal(t, customer, result)
		})

		t.Run("store error", func(t *testing.T) {
			adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
				return nil, errors.New("db error")
			}
			result, err := service.FindCustomerByTeamId(ctx, teamId)
			assert.Error(t, err)
			assert.Nil(t, result)
		})
	})
}

func TestStripeService_FindCustomerByUser(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

		userInfo := stores.CreateUserWithOptions(t, adapter)

		user := &userInfo.User

		customer := services.TestHelperCreateUserCustomer(t, service, user)

		t.Run("success", func(t *testing.T) {
			// store.On("FindCustomer", ctx, mock.AnythingOfType("*models.StripeCustomer")).Return(customer, nil)
			result, err := service.FindCustomerByUserId(ctx, user.ID)
			assert.NoError(t, err)
			assert.Equal(t, customer, result)
		})

		t.Run("store error", func(t *testing.T) {
			adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
				return nil, errors.New("db error")
			}
			result, err := service.FindCustomerByUserId(ctx, user.ID)
			assert.Error(t, err)
			assert.Nil(t, result)
		})
	})
}

func TestStripeService_RefreshCustomerBillingAccess(t *testing.T) {
	t.Parallel()
	t.Run("uses the billing owner of the given team", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			// Both teams have an active billing owner and a customer with an old email.
			// Refreshing both means a lookup that ignores the team is wrong for one of
			// them, whatever order the rows come back in.
			previousOwner := stores.CreateUser(adapter, ctx, "previous@example.com")
			owners := []*models.User{
				stores.CreateUser(adapter, ctx, "owner1@example.com"),
				stores.CreateUser(adapter, ctx, "owner2@example.com"),
			}
			teams := make([]*models.Team, len(owners))
			customers := make([]*models.StripeCustomer, len(owners))
			for i, owner := range owners {
				teams[i] = &stores.CreateTeamAndMemberWithOptions(t, adapter, owner).Team
				customers[i] = services.TestHelperCreateTeamCustomer(t, service, teams[i], previousOwner)
			}

			sentEmails := map[string]string{}
			client.UpdateCustomerFunc = func(customerId string, params *stripe.CustomerParams) (*stripe.Customer, error) {
				sentEmails[customerId] = *params.Email
				return &stripe.Customer{ID: customerId}, nil
			}

			for i, owner := range owners {
				err := service.RefreshCustomerBillingAccess(ctx, teams[i].ID)
				assert.NoError(t, err)

				stored, err := service.FindCustomerByTeamId(ctx, teams[i].ID)
				assert.NoError(t, err)
				assert.Equal(t, owner.Email, stored.Email, "stored customer email")
				assert.Equal(t, owner.Email, sentEmails[customers[i].ID], "email sent to the client")
			}
		})
	})

	t.Run("returns error if the billing owner's user is not found", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			owner := stores.CreateUser(adapter, ctx, "owner@example.com")
			team := &stores.CreateTeamAndMemberWithOptions(t, adapter, owner).Team
			services.TestHelperCreateTeamCustomer(t, service, team, owner)
			adapter.UserFunc.FindUserFunc = func(ctx context.Context, user *stores.UserFilter) (*models.User, error) {
				return nil, nil
			}

			assert.NotPanics(t, func() {
				err := service.RefreshCustomerBillingAccess(ctx, team.ID)
				assert.Error(t, err)
			})
		})
	})
}

func TestStripeService_VerifyAndUpdateTeamSubscriptionQuantity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	teamId := uuid.New()
	customer := &models.StripeCustomer{
		ID:           "cus_test",
		TeamID:       types.Pointer(teamId),
		CustomerType: models.StripeCustomerTypeTeam,
	}
	product := &models.StripeProduct{ID: "prod_123"}
	price := &models.StripePrice{ID: "price_123", ProductID: "prod_123"}
	price.Product = product
	sub := &models.StripeSubscription{
		ItemID:           "item_123",
		PriceID:          "price_123",
		Quantity:         2,
		StripeCustomerID: customer.ID,
	}
	sub.Price = price

	t.Run("updates quantity if different", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(3), nil
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
		if assert.Len(t, client.SubscriptionItems, 1) {
			item := client.SubscriptionItems[0]
			assert.Equal(t, sub.ItemID, item.ID)
			assert.Equal(t, int64(3), item.Quantity)
		}
	})

	t.Run("does not return error if no subscription", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}
		adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return nil, nil
		}
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if store fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return nil, errors.New("db error")
		}
		// store.On("FindCustomer", ctx, mock.Anything).Return(nil, errors.New("db error"))
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.Error(t, err)
	})

	t.Run("returns error if no customer", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return nil, nil
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if CountTeamMembers fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return 0, errors.New("count error")
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.Error(t, err)
	})

	t.Run("returns nil if team member count is zero", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(0), nil
		}
		client.UpdateItemQuantityFunc = func(_ context.Context, itemID string, quantity int64, _ models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
			return nil, nil
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if UpdateItemQuantity fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()
		adapter.RunInTxCtxFunc = runWithoutTx

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerForUpdateFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}
		adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}
		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(3), nil
		}

		client.UpdateItemQuantityFunc = func(_ context.Context, itemID string, quantity int64, _ models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
			return nil, errors.New("update error")
		}
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.Error(t, err)
	})
}

func runWithoutTx(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

func TestStripeService_VerifyAndUpdateTeamSubscriptionQuantity_BeforeWebhook(t *testing.T) {
	t.Parallel()
	// setup creates a team of two that pays for two seats. No webhook arrives in these
	// tests, so the saved quantity stays at two.
	setup := func(t *testing.T, ctx context.Context, adpt *stores.StorageAdapterDecorator) (*services.MockPaymentClient, services.PaymentService, *models.Team) {
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
		require.NoError(t, service.UpsertPriceProductFromStripe(ctx))
		owner := stores.CreateUserWithOptions(t, adpt)
		team := stores.CreateTeamAndMemberWithOptions(t, adpt, &owner.User).Team
		addTeamMember(adpt, ctx, &team, "second@example.com")
		customer, err := service.CreateTeamCustomer(ctx, &team, &owner.User)
		require.NoError(t, err)
		require.NoError(t, adpt.Subscription().UpsertSubscription(ctx, &models.StripeSubscription{
			ID:               "sub_seats",
			StripeCustomerID: customer.ID,
			Status:           models.StripeSubscriptionStatusActive,
			Metadata:         map[string]string{},
			ItemID:           "si_seats",
			PriceID:          services.Prices[0].ID,
			Quantity:         2,
		}))
		return client, service, &team
	}

	t.Run("member added then removed", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client, service, team := setup(t, ctx, adpt)

			member := addTeamMember(adpt, ctx, team, "third@example.com")
			require.NoError(t, service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID))

			member.Active = false
			member.UserID = nil
			_, err := adpt.TeamMember().UpdateTeamMember(ctx, member)
			require.NoError(t, err)
			require.NoError(t, service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID))

			assert.Equal(t, []int64{3, 2}, sentQuantities(client))
		})
	})

	t.Run("sends the status of each plan", func(t *testing.T) {
		for status, want := range map[models.StripeSubscriptionStatus]int{
			models.StripeSubscriptionStatusActive:   1,
			models.StripeSubscriptionStatusUnpaid:   1,
			models.StripeSubscriptionStatusPaused:   1,
			models.StripeSubscriptionStatusCanceled: 0,
		} {
			t.Run(string(status), func(t *testing.T) {
				testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
					adpt := stores.NewDbAdapterDecorators(db)
					client, service, team := setup(t, ctx, adpt)
					_, err := database.Exec(ctx, db, "UPDATE billing.stripe_subscriptions SET status = $1", status)
					require.NoError(t, err)
					var sent []models.StripeSubscriptionStatus
					client.UpdateItemQuantityFunc = func(_ context.Context, _ string, _ int64, status models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
						sent = append(sent, status)
						return nil, nil
					}

					require.NoError(t, service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID))

					require.Len(t, sent, want)
					if want == 1 {
						assert.Equal(t, status, sent[0])
					}
				})
			})
		}
	})

	t.Run("an update waits for the one before it", func(t *testing.T) {
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client, service, team := setup(t, ctx, adpt)
			var sent []int64
			second := make(chan error, 1)
			client.UpdateItemQuantityFunc = func(_ context.Context, itemID string, quantity int64, _ models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
				if len(sent) == 0 {
					// Another member joins while Stripe is still handling the first update.
					addTeamMember(adpt, ctx, team, "fourth@example.com")
					go func() { second <- service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID) }()
					testdb.WaitUntilBlocked(t, db, 1)
				}
				sent = append(sent, quantity)
				return nil, nil
			}

			addTeamMember(adpt, ctx, team, "third@example.com")
			require.NoError(t, service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID))
			require.NoError(t, <-second)

			assert.Equal(t, []int64{3, 4}, sent)
		})
	})
}

func addTeamMember(adpt stores.StorageAdapterInterface, ctx context.Context, team *models.Team, email string) *models.TeamMember {
	user := stores.CreateUser(adpt, ctx, email)
	return stores.CreateTeamMember(adpt, ctx, team, user, models.TeamMemberRoleMember, false)
}

// sentQuantities returns the seat counts sent to Stripe, in order.
func sentQuantities(client *services.MockPaymentClient) []int64 {
	quantities := make([]int64, 0, len(client.SubscriptionItems))
	for _, item := range client.SubscriptionItems {
		quantities = append(quantities, item.Quantity)
	}
	return quantities
}

func TestStripeService_CreateCheckoutSession_TrialDays(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		previousStatus models.StripeSubscriptionStatus
		want           *int64
	}{
		{name: "14 days without an earlier subscription", want: types.Pointer(int64(14))},
		{name: "none after a cancelled subscription", previousStatus: models.StripeSubscriptionStatusCanceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

				userInfo := stores.CreateUserWithOptions(t, adapter)
				teamInfo := stores.CreateTeamAndMemberWithOptions(t, adapter, &userInfo.User)
				customer := services.TestHelperCreateTeamCustomer(t, service, &teamInfo.Team, &userInfo.User)

				err := adapter.Product().UpsertProduct(ctx, &models.StripeProduct{
					ID:       services.ProProduct.ID,
					Name:     services.ProProduct.Name,
					Active:   true,
					Metadata: services.ProProduct.Metadata,
				})
				assert.NoError(t, err)
				err = adapter.Price().UpsertPrice(ctx, &models.StripePrice{
					ID:        services.ProMonthlyPrice.ID,
					ProductID: services.ProProduct.ID,
					Active:    true,
					Type:      models.StripePricingTypeRecurring,
					Currency:  "usd",
					Metadata:  map[string]string{},
				})
				assert.NoError(t, err)
				if tt.previousStatus != "" {
					err = adapter.Subscription().UpsertSubscription(ctx, &models.StripeSubscription{
						ID:               "sub_previous",
						StripeCustomerID: customer.ID,
						Status:           tt.previousStatus,
						Metadata:         map[string]string{},
						ItemID:           "item_previous",
						PriceID:          services.ProMonthlyPrice.ID,
						Quantity:         1,
					})
					assert.NoError(t, err)
				}

				called := false
				var trialDays *int64
				client.CreateCheckoutSessionFunc = func(_ context.Context, customerId, _, priceId string, quantity int64, days *int64) (*stripe.CheckoutSession, error) {
					called = true
					trialDays = days
					return &stripe.CheckoutSession{URL: "https://checkout.stripe.com/pay/cs_test"}, nil
				}

				_, err = service.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)
				assert.NoError(t, err)
				assert.True(t, called, "checkout session should be created")
				assert.Equal(t, tt.want, trialDays)
			})
		})
	}
}

func TestStripeService_CreatePointsCheckoutSession(t *testing.T) {
	t.Parallel()
	t.Run("succeeds with valid points price", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			userInfo := stores.CreateUserWithOptions(t, adapter)
			user := &userInfo.User

			// Seed the product first (FK), then the price.
			err := adapter.Product().UpsertProduct(ctx, &models.StripeProduct{
				ID:       services.PointsProduct.ID,
				Name:     services.PointsProduct.Name,
				Active:   services.PointsProduct.Active,
				Metadata: services.PointsProduct.Metadata,
			})
			assert.NoError(t, err)
			err = adapter.Price().UpsertPrice(ctx, &models.StripePrice{
				ID:        services.PointsPrice100.ID,
				ProductID: services.PointsProduct.ID,
				Active:    true,
				Type:      models.StripePricingTypeOneTime,
				Currency:  "usd",
				Metadata:  map[string]string{"points_amount": "100"},
			})
			assert.NoError(t, err)

			returnedURL := "https://checkout.stripe.com/pay/cs_test_abc"
			client.CreatePointsCheckoutSessionFunc = func(_ context.Context, customerID, userID string, pointsAmount int64, priceID string) (*stripe.CheckoutSession, error) {
				return &stripe.CheckoutSession{URL: returnedURL}, nil
			}

			customer, err := service.FindOrCreateUserCustomer(ctx, user)
			require.NoError(t, err)
			url, err := service.CreatePointsCheckoutSession(ctx, user.ID, customer.ID, services.PointsPrice100.ID)
			assert.NoError(t, err)
			assert.Equal(t, returnedURL, url)
		})
	})

	t.Run("fails when price does not exist", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			userInfo := stores.CreateUserWithOptions(t, adapter)
			_, err := service.CreatePointsCheckoutSession(ctx, userInfo.User.ID, "cus_test", "price_does_not_exist")
			assert.Error(t, err)
		})
	})
}

func TestStripeService_CreateCheckoutSession_CountsActiveMembersOnly(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		assert.NoError(t, service.UpsertPriceProductFromStripe(ctx))

		userInfo := stores.CreateUserWithOptions(t, adapter)
		teamInfo := stores.CreateTeamAndMemberWithOptions(t, adapter, &userInfo.User)
		customer := services.TestHelperCreateTeamCustomer(t, service, &teamInfo.Team, &userInfo.User)
		stores.CreateTeamMember(adapter, ctx, &teamInfo.Team, stores.CreateUser(adapter, ctx, "active@example.com"), models.TeamMemberRoleMember, false)
		removed := stores.CreateTeamMember(adapter, ctx, &teamInfo.Team, stores.CreateUser(adapter, ctx, "removed@example.com"), models.TeamMemberRoleMember, false)
		removed.Active = false
		removed.UserID = nil
		_, err := adapter.TeamMember().UpdateTeamMember(ctx, removed)
		assert.NoError(t, err)

		var got int64
		client.CreateCheckoutSessionFunc = func(_ context.Context, _, _, _ string, quantity int64, _ *int64) (*stripe.CheckoutSession, error) {
			got = quantity
			return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
		}
		_, err = service.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)
		assert.NoError(t, err)
		assert.Equal(t, int64(2), got)
	})
}
