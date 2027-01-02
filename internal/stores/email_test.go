package stores_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// The database refuses an email with capitals in every table that has a unique one. So code that
// forgets to lower an email fails at once, and can't create a second account.
func TestEmails_DatabaseRefusesCapitals(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct{ constraint, insert string }{
		{"users_email_lowercase", "INSERT INTO auth.users (email) VALUES ('Name@example.com')"},
		{"players_email_lowercase", "INSERT INTO gaming.players (email) VALUES ('Name@example.com')"},
		{"team_invitations_email_lowercase", `INSERT INTO org.team_invitations (team_id, inviter_member_id, email, role, token, status, expires_at)
			VALUES (gen_random_uuid(), gen_random_uuid(), 'Name@example.com', 'member', 'token', 'pending', now())`},
	}
	for _, tt := range tests {
		// Each insert has its own transaction, because Postgres ends it after an error.
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			_, err := db.Exec(ctx, tt.insert)
			assert.ErrorContains(t, err, tt.constraint)
		})
	}
}

// A player or team member is found by their email, however it is typed.
func TestEmails_FindIgnoresCapitals(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		// A player who was saved with capitals.
		player, err := adapter.Gaming().CreatePlayer(ctx, &models.Player{Email: "Player@Example.com"})
		require.NoError(t, err)
		found, err := adapter.Gaming().FindPlayer(ctx, &stores.PlayersFilter{Emails: []string{"PLAYER@example.com"}})
		require.NoError(t, err)
		require.NotNil(t, found)
		assert.Equal(t, player.ID, found.ID)

		// A member of a team.
		user := stores.CreateUser(adapter, ctx, "Member@Example.com")
		team, err := adapter.TeamGroup().CreateTeam(ctx, "Team", "team")
		require.NoError(t, err)
		member, err := adapter.TeamMember().CreateTeamMember(ctx, &models.TeamMember{
			TeamID: team.ID, UserID: &user.ID, Role: models.TeamMemberRoleMember, Active: true,
		})
		require.NoError(t, err)
		members, err := adapter.TeamMember().FindTeamMembers(ctx, &stores.TeamMemberFilter{
			TeamIds: []uuid.UUID{team.ID}, UserEmails: []string{"MEMBER@example.com"},
		})
		require.NoError(t, err)
		require.Len(t, members, 1)
		assert.Equal(t, member.ID, members[0].ID)
	})
}
