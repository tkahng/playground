package apis_test

import (
	"context"
	"testing"

	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestMain(m *testing.M) {
	testdb.Main(m, func(ctx context.Context, db database.Dbx) error {
		return stores.NewStorageAdapter(db).Rbac().CreateTeamRolePermissions(ctx, shared.KnownTeamRolePermissionsMap)
	})
}
