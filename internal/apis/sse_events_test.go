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
	api := apis.NewAppApiWithRouter(core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{}))
	api.RegisterRoutes()
	paths := api.Api().OpenAPI().Paths
	streamSpec := func(path string) string {
		require.Contains(t, paths, path)
		spec, err := json.Marshal(paths[path].Get)
		require.NoError(t, err)
		return string(spec)
	}
	teamStream := streamSpec("/api/team-members/{team-member-id}/sse")
	playerStream := streamSpec("/api/players/{player-id}/sse")

	files, err := filepath.Glob("../notification/*.go")
	require.NoError(t, err)
	kind := regexp.MustCompile(`Kind\(\) string \{\s*return "(\w+)"`)
	found := 0
	for _, file := range files {
		source, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, match := range kind.FindAllStringSubmatch(string(source), -1) {
			found++
			stream := playerStream
			if notification.IsValidTeamNotificationType(match[1]) {
				stream = teamStream
			}
			assert.True(t, strings.Contains(stream, `"title":"Event `+match[1]+`"`), "its stream doesn't list %s", match[1])
		}
	}
	assert.NotZero(t, found)
}
