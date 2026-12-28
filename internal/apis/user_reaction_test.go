package apis_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/sse"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/userreaction"
)

// The Say hello page is public. Its stats return only what the page shows of the last hello.
func TestUserReactionStats_ReturnOnlyWhatThePageShows(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		hello := createHello(t, ctx, db)

		// Ask for the stats without signing in, as the page does.
		w := testApi.TestApi.Get("/user-reactions/stats")
		require.Equal(t, http.StatusOK, w.Code)

		var stats struct {
			LastCreated map[string]any `json:"last_created"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &stats))
		assertPublicHello(t, hello, stats.LastCreated)
		assertNoVisitorDetails(t, w.Body.String())
	})
}

// The live stream sends each new hello to every open page, with the same fields as the stats.
func TestUserReactionStream_SendsOnlyWhatThePageShows(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		hello := createHello(t, ctx, db)

		// Handle the event of a new hello, and keep the message instead of sending it.
		stream := &recordingStream{}
		handler := userreaction.NewUserReactionEventHandler(slog.Default(), stores.NewDbUserReactionStore(db), stream)
		require.NoError(t, handler.OnUserReactionCreated(ctx, &userreaction.UserReactionCreated{UserReaction: hello}))

		// Read the message as the browser gets it.
		message, err := json.Marshal(stream.sent)
		require.NoError(t, err)
		var event struct {
			Stats struct {
				LastCreated map[string]any `json:"last_created"`
			} `json:"user_reaction_stats"`
		}
		require.NoError(t, json.Unmarshal(message, &event))
		assertPublicHello(t, hello, event.Stats.LastCreated)
		assertNoVisitorDetails(t, string(message))
	})
}

const (
	visitorAddress = "203.0.113.7"
	visitorCity    = "Paris"
)

// createHello saves a hello with an address and a city, which the app stores but doesn't show.
func createHello(t *testing.T, ctx context.Context, db database.Dbx) *models.UserReaction {
	t.Helper()
	hello, err := stores.NewDbUserReactionStore(db).CreateUserReaction(ctx, &models.UserReaction{
		Type:      "hello",
		IpAddress: types.Pointer(visitorAddress),
		City:      types.Pointer(visitorCity),
		Country:   types.Pointer("FR"),
	})
	require.NoError(t, err)
	return hello
}

// assertPublicHello checks that got is this hello, and has no fields besides the public ones.
func assertPublicHello(t *testing.T, hello *models.UserReaction, got map[string]any) {
	t.Helper()
	assert.Equal(t, hello.ID.String(), got["id"])
	assert.Equal(t, "FR", got["country"])
	assert.Contains(t, got, "created_at")
	assert.Len(t, got, 3, "only the ID, country and time are public")
}

// assertNoVisitorDetails checks the whole response, not only the part about the last hello.
func assertNoVisitorDetails(t *testing.T, response string) {
	t.Helper()
	assert.NotContains(t, response, visitorAddress)
	assert.NotContains(t, response, visitorCity)
}

// recordingStream keeps the last message instead of sending it to browsers.
type recordingStream struct {
	sse.Manager
	sent any
}

func (s *recordingStream) Send(_ string, data any) error {
	s.sent = data
	return nil
}
