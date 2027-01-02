package stores

import (
	"context"
	"reflect"
	"testing"

	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestDbUserReactionStore_CountUserReactions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := NewDbUserReactionStore(db)
		var reactions []*models.UserReaction
		for range 10 {
			reaction, err := store.CreateUserReaction(ctx, &models.UserReaction{
				Reaction:  types.Pointer("hello"),
				Type:      "hello",
				IpAddress: types.Pointer("hello"),
				City:      types.Pointer("los angeles"),
				Country:   types.Pointer("us"),
			})
			if err != nil {
				t.Fatalf("Failed to create user reaction: %v", err)
			}
			reactions = append(reactions, reaction)
		}
		t.Log(len(reactions))
		count, err := store.CountUserReactions(ctx, nil)
		if err != nil {
			t.Fatalf("Failed to count user reactions: %v", err)
		}
		if count != 10 {
			t.Fatalf("Expected 10 user reactions, got %d", count)
		}
	})
}

func TestNewDbUserReactionStore(t *testing.T) {
	t.Parallel()
	type args struct {
		db database.Dbx
	}
	tests := []struct {
		name string
		args args
		want *DbUserReactionStore
	}{
		// TODO: Add test cases.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewDbUserReactionStore(tt.args.db); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("NewDbUserReactionStore() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDbUserReactionStore_CreateUserReaction(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := NewDbUserReactionStore(db)
		_, err := store.CreateUserReaction(ctx, &models.UserReaction{
			Reaction:  types.Pointer("hello"),
			Type:      "hello",
			IpAddress: types.Pointer("hello"),
			City:      types.Pointer("los angeles"),
			Country:   types.Pointer("us"),
		})
		if err != nil {
			t.Fatalf("Failed to count user reactions: %v", err)
		}
	})
}

func TestDbUserReactionStore_CountByCountry(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := NewDbUserReactionStore(db)
		var reactions []*models.UserReaction
		for range 10 {
			reaction, err := store.CreateUserReaction(ctx, &models.UserReaction{
				Reaction:  types.Pointer("hello"),
				Type:      "hello",
				IpAddress: types.Pointer("hello"),
				City:      types.Pointer("los angeles"),
				Country:   types.Pointer("us"),
			})
			if err != nil {
				t.Fatalf("Failed to create user reaction: %v", err)
			}
			reactions = append(reactions, reaction)
		}
		for range 5 {
			reaction, err := store.CreateUserReaction(ctx, &models.UserReaction{
				Reaction:  types.Pointer("hello"),
				Type:      "hello",
				IpAddress: types.Pointer("hello"),
				City:      types.Pointer("paris"),
				Country:   types.Pointer("fr"),
			})
			if err != nil {
				t.Fatalf("Failed to create user reaction: %v", err)
			}
			reactions = append(reactions, reaction)
		}
		for range 3 {
			reaction, err := store.CreateUserReaction(ctx, &models.UserReaction{
				Reaction:  types.Pointer("hello"),
				Type:      "hello",
				IpAddress: types.Pointer("hello"),
				City:      types.Pointer("beijing"),
				Country:   types.Pointer("cn"),
			})
			if err != nil {
				t.Fatalf("Failed to create user reaction: %v", err)
			}
			reactions = append(reactions, reaction)
		}
		t.Log(len(reactions))

		countryCounts, err := store.CountByCountry(ctx, &UserReactionFilter{
			PaginatedInput: PaginatedInput{
				Page:    0,
				PerPage: 3,
			},
		})
		if err != nil {
			t.Fatalf("Failed to count user reactions: %v", err)
		}
		if len(countryCounts) != 3 {
			t.Fatalf("Expected 10 user reactions, got %d", len(countryCounts))
		}
		for _, c := range countryCounts {
			switch c.Country {
			case "us":
				if c.TotalReactions != 10 {
					t.Fatalf("Expected 10 user reactions for us, got %d", c.TotalReactions)
				}
			case "fr":
				if c.TotalReactions != 5 {
					t.Fatalf("Expected 5 user reactions for fr, got %d", c.TotalReactions)
				}
			case "cn":
				if c.TotalReactions != 3 {
					t.Fatalf("Expected 3 user reactions for cn, got %d", c.TotalReactions)
				}
			default:
				t.Fatalf("Unexpected country %q with count %d", c.Country, c.TotalReactions)
			}
		}
	})
}

// The top countries list only countries with a name. Hellos from an unknown country are saved with
// an empty one, and they must not take one of the few places in the list either.
func TestDbUserReactionStore_CountByCountry_SkipsUnknownCountries(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := NewDbUserReactionStore(db)

		// The empty country has the most hellos, so it would come first. One hello has no country at all.
		for _, country := range []*string{
			types.Pointer(""), types.Pointer(""), nil, types.Pointer("FR"),
		} {
			_, err := store.CreateUserReaction(ctx, &models.UserReaction{Type: "hello", Country: country})
			if err != nil {
				t.Fatalf("Failed to create user reaction: %v", err)
			}
		}

		// Ask for one country only. France must get that place.
		got, err := store.CountByCountry(ctx, &UserReactionFilter{PaginatedInput: PaginatedInput{PerPage: 1}})
		if err != nil {
			t.Fatalf("Failed to count user reactions: %v", err)
		}
		want := []*ReactionByCountry{{Country: "FR", TotalReactions: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Expected only France, got %+v", got)
		}
	})
}
