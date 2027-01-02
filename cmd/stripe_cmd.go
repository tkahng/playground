package cmd

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
)

func NewStripeCmd() *cobra.Command {
	stripeCmd.AddCommand(stripeSyncCmd, stripeRolesCmd)
	return stripeCmd
}

var stripeCmd = &cobra.Command{
	Use:   "stripe",
	Short: "stripe",
}

var stripeSyncCmd = &cobra.Command{
	Use:   "sync",
	Short: "stripe sync",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		dbconf := conf.GetConfig[conf.DBConfig]()
		stripeconfig := conf.GetConfig[conf.StripeConfig]()

		dbx, err := database.CreateNewQueriesContext(ctx, dbconf.GetDatabaseURL())
		if err != nil {
			return err
		}
		defer dbx.Close()
		adapter := stores.NewStorageAdapter(dbx)
		client := services.NewPaymentClient(stripeconfig)
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

		// A product that couldn't be synced doesn't keep the others from getting their plan features.
		return errors.Join(service.UpsertPriceProductFromStripe(ctx), services.SyncPlanFeatures(ctx, adapter))
	},
}

var stripeRolesCmd = &cobra.Command{
	Use:   "role",
	Short: "stripe role",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		dbconf := conf.GetConfig[conf.DBConfig]()
		stripeconfig := conf.GetConfig[conf.StripeConfig]()

		dbx, err := database.CreateNewQueriesContext(ctx, dbconf.GetDatabaseURL())
		if err != nil {
			return err
		}
		defer dbx.Close()
		adapter := stores.NewStorageAdapter(dbx)
		client := services.NewPaymentClient(stripeconfig)
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		// Create the payment service
		return service.SyncPerms(ctx)
	},
}
