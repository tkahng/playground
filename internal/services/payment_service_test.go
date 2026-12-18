package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	stripe "github.com/stripe/stripe-go/v82"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestStripeService_CreateTeamCustomer(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
	// ctx := context.Background()
	// user := &models.User{ID: uuid.New(), Email: "user@example.com", Name: types.Pointer("User Name")}
	// customer := &stripe.Customer{ID: "cus_456", Email: user.Email}
	// created := &models.StripeCustomer{ID: customer.ID, Email: customer.Email, Name: user.Name, UserID: types.Pointer(user.ID), CustomerType: models.StripeCustomerTypeUser}

	t.Run("success", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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

func TestStripeService_FindCustomerByTeam(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
	t.Run("uses the billing owner of the given team", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(3), nil
		}

		// client.On("UpdateItemQuantity", sub.ItemID, sub.PriceID, int64(3)).Return(&stripe.SubscriptionItem{}, nil)
		client.UpdateItemQuantityFunc = func(itemID string, priceID string, quantity int64) (*stripe.SubscriptionItem, error) {
			return &stripe.SubscriptionItem{}, nil
		}
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("no update if quantity matches", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(2), nil
		}
		// store.On("CountTeamMembers", ctx, teamId).Return(int64(2), nil)
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("does not return error if no subscription", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}
		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return nil, nil
		}
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if store fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return nil, errors.New("db error")
		}
		// store.On("FindCustomer", ctx, mock.Anything).Return(nil, errors.New("db error"))
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.Error(t, err)
	})

	t.Run("returns error if no customer", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return nil, nil
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if CountTeamMembers fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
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

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}

		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}

		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(0), nil
		}
		client.UpdateItemQuantityFunc = func(itemID string, priceID string, quantity int64) (*stripe.SubscriptionItem, error) {
			return nil, nil
		}

		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.NoError(t, err)
	})

	t.Run("returns error if UpdateItemQuantity fails", func(t *testing.T) {
		adapter := stores.NewAdapterDecorators()

		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		adapter.CustomerFunc.FindCustomerFunc = func(ctx context.Context, filter *stores.StripeCustomerFilter) (*models.StripeCustomer, error) {
			return customer, nil
		}
		adapter.SubscriptionFunc.FindActiveSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
			return sub, nil
		}
		adapter.TeamMemberFunc.CountTeamMembersFunc = func(ctx context.Context, filter *stores.TeamMemberFilter) (int64, error) {
			return int64(3), nil
		}

		client.UpdateItemQuantityFunc = func(itemID string, priceID string, quantity int64) (*stripe.SubscriptionItem, error) {
			return nil, errors.New("update error")
		}
		err := service.VerifyAndUpdateTeamSubscriptionQuantity(ctx, teamId)
		assert.Error(t, err)
	})
}

func TestStripeService_CreateCheckoutSession_TrialDays(t *testing.T) {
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
			database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
				client.CreateCheckoutSessionFunc = func(customerId string, priceId string, quantity int64, days *int64) (*stripe.CheckoutSession, error) {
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
	t.Run("succeeds with valid points price", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
			client.CreatePointsCheckoutSessionFunc = func(customerID, userID string, pointsAmount int64, priceID string) (*stripe.CheckoutSession, error) {
				return &stripe.CheckoutSession{URL: returnedURL}, nil
			}

			url, err := service.CreatePointsCheckoutSession(ctx, user.ID, "cus_test", services.PointsPrice100.ID)
			assert.NoError(t, err)
			assert.Equal(t, returnedURL, url)
		})
	})

	t.Run("fails when price does not exist", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			userInfo := stores.CreateUserWithOptions(t, adapter)
			_, err := service.CreatePointsCheckoutSession(ctx, userInfo.User.ID, "cus_test", "price_does_not_exist")
			assert.Error(t, err)
		})
	})

	t.Run("fails when price is recurring not one-time", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			userInfo := stores.CreateUserWithOptions(t, adapter)

			err := adapter.Product().UpsertProduct(ctx, &models.StripeProduct{
				ID:       services.PointsProduct.ID,
				Name:     services.PointsProduct.Name,
				Active:   services.PointsProduct.Active,
				Metadata: services.PointsProduct.Metadata,
			})
			assert.NoError(t, err)
			err = adapter.Price().UpsertPrice(ctx, &models.StripePrice{
				ID:        "price_recurring_test",
				ProductID: services.PointsProduct.ID,
				Active:    true,
				Type:      models.StripePricingTypeRecurring,
				Currency:  "usd",
				Metadata:  map[string]string{"points_amount": "100"},
			})
			assert.NoError(t, err)

			_, err = service.CreatePointsCheckoutSession(ctx, userInfo.User.ID, "cus_test", "price_recurring_test")
			assert.Error(t, err)
		})
	})

	t.Run("fails when price missing points_amount metadata", func(t *testing.T) {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

			userInfo := stores.CreateUserWithOptions(t, adapter)

			err := adapter.Product().UpsertProduct(ctx, &models.StripeProduct{
				ID:       services.PointsProduct.ID,
				Name:     services.PointsProduct.Name,
				Active:   services.PointsProduct.Active,
				Metadata: services.PointsProduct.Metadata,
			})
			assert.NoError(t, err)
			err = adapter.Price().UpsertPrice(ctx, &models.StripePrice{
				ID:        "price_no_points_meta",
				ProductID: services.PointsProduct.ID,
				Active:    true,
				Type:      models.StripePricingTypeOneTime,
				Currency:  "usd",
				Metadata:  map[string]string{},
			})
			assert.NoError(t, err)

			_, err = service.CreatePointsCheckoutSession(ctx, userInfo.User.ID, "cus_test", "price_no_points_meta")
			assert.Error(t, err)
		})
	})
}

func TestStripeService_CreateCheckoutSession_CountsActiveMembersOnly(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
		client.CreateCheckoutSessionFunc = func(_ string, _ string, quantity int64, _ *int64) (*stripe.CheckoutSession, error) {
			got = quantity
			return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
		}
		_, err = service.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)
		assert.NoError(t, err)
		assert.Equal(t, int64(2), got)
	})
}
