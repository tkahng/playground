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
	"github.com/tkahng/playground/internal/tools/geocoder"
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

// A visitor who shares their position is counted for the country they are in, also when it is small
// and has no provinces.
func TestCreateUserReaction_SavesTheCountryOfThePosition(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// Singapore, without a province, and the nearest city in Malaysia.
		require.NoError(t, stores.NewGisStore(db).CreateManyPopulatedPlaces(ctx, []*models.PopulatedPlace{
			{Name: "Singapore", IsoA2: "SG", Geom: geocoder.PointFromLonLat(103.8538748, 1.2949793)},
			{Name: "Johor Bahru", IsoA2: "MY", Adm1name: "Johor", Geom: geocoder.PointFromLonLat(103.7280944, 1.4819705)},
		}))

		// Say hello from Singapore's airport.
		w := testApi.TestApi.Post("/user-reactions", helloFrom(1.3644, 103.9915))
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

		hello, err := stores.NewDbUserReactionStore(db).GetLastReaction(ctx)
		require.NoError(t, err)
		require.NotNil(t, hello)
		assert.Equal(t, "SG", *hello.Country)
		assert.Equal(t, "Singapore", *hello.City)
	})
}

// A hello still counts when the visitor's address belongs to no country, such as one in a private
// network. It is the last hello, with an empty country, but not one of the top countries.
func TestCreateUserReaction_KeepsAHelloFromAnUnknownCountry(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// Say hello without a position, from an address reserved for documentation.
		w := testApi.TestApi.Post("/user-reactions", "X-Forwarded-For: "+visitorAddress, map[string]any{"type": "hello"})
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

		// Read the stats as the page does.
		w = testApi.TestApi.Get("/user-reactions/stats")
		require.Equal(t, http.StatusOK, w.Code)
		var stats userreaction.UserReactionStats
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &stats))

		// The hello is counted and shown, and no country without a name is listed.
		assert.EqualValues(t, 1, stats.TotalReactions)
		require.NotNil(t, stats.LastCreated)
		assert.Empty(t, stats.LastCreated.Country)
		assert.Empty(t, stats.TopFiveCountries)
	})
}

// A position that doesn't exist on Earth is refused, and the answer names the wrong field.
// Otherwise it would be counted for whichever place happens to be nearest.
func TestCreateUserReaction_RefusesImpossibleCoordinates(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// With a place in the table, any position that gets through is saved.
		require.NoError(t, stores.NewGisStore(db).CreateManyPopulatedPlaces(ctx, []*models.PopulatedPlace{
			{Name: "Singapore", IsoA2: "SG", Geom: geocoder.PointFromLonLat(103.8538748, 1.2949793)},
		}))

		// Each case is just outside one of the four limits.
		for _, tt := range []struct {
			latitude, longitude float64
			wrongField          string
		}{
			{90.1, 0, "body.coordinates.latitude"},
			{-90.1, 0, "body.coordinates.latitude"},
			{0, 180.1, "body.coordinates.longitude"},
			{0, -180.1, "body.coordinates.longitude"},
		} {
			w := testApi.TestApi.Post("/user-reactions", helloFrom(tt.latitude, tt.longitude))
			assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
			assert.Contains(t, w.Body.String(), tt.wrongField)
		}

		// None of them was saved.
		count, err := stores.NewDbUserReactionStore(db).CountUserReactions(ctx, nil)
		require.NoError(t, err)
		assert.Zero(t, count)
	})
}

// helloFrom is the body the page sends when the visitor shares their position.
func helloFrom(latitude, longitude float64) map[string]any {
	return map[string]any{
		"type":        "hello",
		"coordinates": map[string]any{"latitude": latitude, "longitude": longitude},
	}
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
