package apis_test

import (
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
)

// An event that its stream doesn't list is sent without a name, and the UI ignores it.
func TestSseStreams_ListEveryNotification(t *testing.T) {
	t.Parallel()
	api := apis.NewAppApiWithRouter(core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{}))
	api.RegisterRoutes()
	spec, err := api.Api().OpenAPI().YAML()
	require.NoError(t, err)

	files, err := filepath.Glob("../notification/*.go")
	require.NoError(t, err)
	kind := regexp.MustCompile(`Kind\(\) string \{\s*return "(\w+)"`)
	found := 0
	for _, file := range files {
		source, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, match := range kind.FindAllStringSubmatch(string(source), -1) {
			found++
			assert.True(t, strings.Contains(string(spec), "title: Event "+match[1]+"\n"), "no stream lists %s", match[1])
		}
	}
	assert.NotZero(t, found)
}
