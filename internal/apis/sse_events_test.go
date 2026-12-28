package apis_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/notification"
)

// An event that its stream doesn't list is sent without a name, and the UI ignores it.
func TestSseStreams_ListEveryNotification(t *testing.T) {
	t.Parallel()

	// Build the API description. It lists the events of each stream, and needs no database.
	api := apis.NewAppApiWithRouter(core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{}))
	api.RegisterRoutes()
	paths := api.Api().OpenAPI().Paths

	// streamSpec returns the description of one stream as text.
	streamSpec := func(path string) string {
		require.Contains(t, paths, path)
		spec, err := json.Marshal(paths[path].Get)
		require.NoError(t, err)
		return string(spec)
	}

	// The app has two streams: one for a team member and one for a player.
	teamStream := streamSpec("/api/team-members/{team-member-id}/sse")
	playerStream := streamSpec("/api/players/{player-id}/sse")

	// Read the event types from the source code, so that a new one is checked without changing this
	// test. Each type returns its name from a Kind method.
	files, err := filepath.Glob("../notification/*.go")
	require.NoError(t, err)
	kind := regexp.MustCompile(`Kind\(\) string \{\s*return "(\w+)"`)

	// Check each type against its own stream, and count them.
	found := 0
	for _, file := range files {
		source, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, match := range kind.FindAllStringSubmatch(string(source), -1) {
			found++

			// Team events are sent on the team's stream, and all others on the player's.
			stream := playerStream
			if notification.IsValidTeamNotificationType(match[1]) {
				stream = teamStream
			}

			// assert.Contains would print the whole description when it fails.
			assert.True(t, strings.Contains(stream, `"title":"Event `+match[1]+`"`), "its stream doesn't list %s", match[1])
		}
	}

	// If the pattern above stops matching, the loop checks nothing and would always pass.
	assert.NotZero(t, found)
}
