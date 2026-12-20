package database_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/tools/security"
)

func TestCreateDatabaseWithTemplate(t *testing.T) {
	cfg := conf.ZeroEnvConfig()
	cfg.Db.Db = "postgres"
	dbx, err := database.CreatePool(context.Background(), cfg.Db.GetDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer dbx.Close()
	name := fmt.Sprintf("playground_test_%s", security.RandomString(10))
	err = database.CreateDatabaseWithTemplate(context.Background(), dbx, name, "playground_test")
	if err != nil {
		t.Fatal(err)
	}
	err = database.DeleteDatabase(context.Background(), dbx, name)
	if err != nil {
		t.Fatal(err)
	}
}
