package cmd

import (
	"github.com/spf13/cobra"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
)

// NewOpenApiCmd prints the API description that the UI's types are generated from.
func NewOpenApiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "openapi",
		Short: "Print the OpenAPI description of the API",
		Long:  `Prints the OpenAPI description of the API. Needs no settings, database or running server.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Routes are only registered, never called, so nothing uses the empty database.
			api := apis.NewAppApiWithRouter(core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{}))
			api.RegisterRoutes()
			spec, err := api.Api().OpenAPI().YAML()
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(spec)
			return err
		},
	}
}
