package apis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/filesystem"
	"github.com/tkahng/playground/internal/tools/filesystem/filesystemtest"
)

// skipContainer skips the test when -short is passed (container tests are slow).
func skipContainer(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping container test in short mode")
	}
}

// buildMultipart builds a multipart/form-data body containing one file field.
func buildMultipart(t testing.TB, fieldName, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	buf := &bytes.Buffer{}
	w := multipart.NewWriter(buf)
	fw, err := w.CreateFormFile(fieldName, filename)
	require.NoError(t, err)
	_, err = io.Copy(fw, bytes.NewReader(content))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf, w.FormDataContentType()
}

// openDeletedFiles counts files of at least minSize bytes that this process
// still holds open after they were deleted. Their disk space is not freed.
func openDeletedFiles(minSize int64) int {
	count := 0
	for fd := range 1024 {
		var st syscall.Stat_t
		if syscall.Fstat(fd, &st) == nil && st.Nlink == 0 && st.Size >= minSize {
			count++
		}
	}
	return count
}

// uploadTempFiles returns the temp files of uploads that are exactly size bytes.
func uploadTempFiles(t testing.TB, size int64) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(os.TempDir(), "multipart-*"))
	require.NoError(t, err)
	var found []string
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Size() == size {
			found = append(found, path)
		}
	}
	return found
}

// buildMedium constructs a Medium model from a filesystem FileDto and a user ID.
func buildMedium(userID uuid.UUID, dto *filesystem.FileDto) *models.Medium {
	pub := dto.PublicURL
	return &models.Medium{
		UserID:           &userID,
		StorageKey:       dto.StorageKey,
		PublicURL:        &pub,
		MimeType:         dto.MimeType,
		Size:             dto.Size,
		OriginalFilename: dto.OriginalName,
		Extension:        dto.Extension,
		Disk:             dto.Disk,
		Directory:        dto.Directory,
		Filename:         dto.Filename,
	}
}

// ── UploadMedia ───────────────────────────────────────────────────────────────

func TestApi_UploadMedia(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
			header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

			content := []byte("hello from minio integration test")
			body, ct := buildMultipart(t, "files", "hello.txt", content)

			tests := []apis.ApiScenario{
				{
					Name:           "authenticated user uploads file — persisted in media store",
					Method:         http.MethodPost,
					URL:            "/media",
					Body:           body,
					ExpectedStatus: http.StatusNoContent,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{header, "Content-Type: " + ct}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						medias, err := app.Adapter().Media().FindMedia(ctx, nil)
						require.NoError(t, err)
						require.Len(t, medias, 1)
						assert.Equal(t, cfg.BucketName, medias[0].Disk)
						assert.Equal(t, "hello.txt", medias[0].OriginalFilename)
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}

func TestApi_UploadMedia_SavesOnlyFiles(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not an upload"))
	}))
	defer source.Close()

	filesystemtest.WithBucket(t, func(_ context.Context, fs filesystem.FileSystem, _ conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
			header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

			body := &bytes.Buffer{}
			form := multipart.NewWriter(body)
			file, err := form.CreateFormFile("files", "hello.txt")
			require.NoError(t, err)
			_, err = file.Write([]byte("hello"))
			require.NoError(t, err)
			require.NoError(t, form.WriteField("urls", source.URL+"/other.txt"))
			require.NoError(t, form.Close())

			scenario := apis.ApiScenario{
				Name:           "other form fields are ignored",
				Method:         http.MethodPost,
				URL:            "/media",
				Body:           body,
				Headers:        []string{header, "Content-Type: " + form.FormDataContentType()},
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					medias, err := app.Adapter().Media().FindMedia(ctx, nil)
					require.NoError(t, err)
					require.Len(t, medias, 1)
					assert.Equal(t, "hello.txt", medias[0].OriginalFilename)
				},
			}
			scenario.Test(t)
		})
	})
}

func TestApi_UploadMedia_Unauthenticated(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		body, ct := buildMultipart(t, "files", "file.txt", []byte("data"))

		tests := []apis.ApiScenario{
			{
				// Auth middleware rejects unauthenticated requests with 401 before the handler runs.
				Name:            "unauthenticated upload returns 401",
				Method:          http.MethodPost,
				URL:             "/media",
				Body:            body,
				ExpectedStatus:  http.StatusUnauthorized,
				ExpectedContent: []string{`"status":401`},
				TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					scenario.Headers = []string{"Content-Type: " + ct}
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

// ── UploadMedia size limit ────────────────────────────────────────────────────

func TestApi_UploadMedia_SizeLimit(t *testing.T) {
	t.Parallel()
	// Does not require a real MinIO — the size check fires before any S3 call.
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		// Over the 50 MB limit. The random part identifies this upload's temp file.
		oversize := make([]byte, 51*1024*1024+rand.IntN(1024*1024))
		body, ct := buildMultipart(t, "files", "big.bin", oversize)
		hugeBody, hugeCt := buildMultipart(t, "files", "huge.bin", make([]byte, 101*1024*1024))

		tests := []apis.ApiScenario{
			{
				Name:            "file over 50 MB is rejected with 413",
				Method:          http.MethodPost,
				URL:             "/media",
				Body:            body,
				ExpectedStatus:  http.StatusRequestEntityTooLarge,
				ExpectedContent: []string{`"status":413`},
				TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					scenario.Headers = []string{header, "Content-Type: " + ct}
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					assert.Empty(t, uploadTempFiles(t, int64(len(oversize))), "temp file was not removed")
					assert.Zero(t, openDeletedFiles(int64(len(oversize))), "uploaded file was not closed")
				},
			},
			{
				Name:            "request over 100 MB is rejected with 413 before the file check",
				Method:          http.MethodPost,
				URL:             "/media",
				Body:            hugeBody,
				ExpectedStatus:  http.StatusRequestEntityTooLarge,
				ExpectedContent: []string{"request body is too large", "104857600"},
				TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					scenario.Headers = []string{header, "Content-Type: " + hugeCt}
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

// ── GetMedia ──────────────────────────────────────────────────────────────────

func TestApi_GetMedia(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
			header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

			// Upload a real file directly to MinIO and record it in the DB.
			content := []byte("get-media integration test content")
			dto, err := fs.PutFileFromBytes(fsCtx, content, "test-get.txt")
			require.NoError(t, err)

			medium, err := testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(user.User.ID, dto))
			require.NoError(t, err)

			tests := []apis.ApiScenario{
				{
					Name:           "get media returns record with stable public URL",
					Method:         http.MethodGet,
					URL:            fmt.Sprintf("/media/%s", medium.ID),
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{header}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result struct {
							ID       uuid.UUID `json:"id"`
							Filename string    `json:"filename"`
							URL      string    `json:"url"`
						}
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, medium.ID, result.ID)
						assert.NotEmpty(t, result.URL)
						// Public URL must be credential-free and serve the uploaded bytes.
						resp, err := http.Get(result.URL) //nolint:noctx
						require.NoError(t, err)
						defer resp.Body.Close()
						require.Equal(t, http.StatusOK, resp.StatusCode)
						got, err := io.ReadAll(resp.Body)
						require.NoError(t, err)
						assert.Equal(t, content, got)
					},
				},
				{
					Name:            "get nonexistent media ID returns 404",
					Method:          http.MethodGet,
					URL:             fmt.Sprintf("/media/%s", uuid.New()),
					ExpectedStatus:  http.StatusNotFound,
					ExpectedContent: []string{`"status":404`},
					TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{header}
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}

// ── UpdateMedia ───────────────────────────────────────────────────────────────

func TestApi_UpdateMedia_Ownership(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			owner := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("media-owner@test.local"), core.UserWithVerifiedNow())
			other := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("media-other@test.local"), core.UserWithVerifiedNow())
			admin := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("media-admin@test.local"),
				core.UserWithVerifiedNow(),
				core.UserWithPermission(shared.PermissionNameAdmin),
			)

			ownerHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, owner.User.Email)
			otherHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, other.User.Email)
			adminHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, admin.User.Email)

			dto, err := fs.PutFileFromBytes(fsCtx, []byte("ownership test"), "ownership.txt")
			require.NoError(t, err)
			medium, err := testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(owner.User.ID, dto))
			require.NoError(t, err)

			altText := "updated alt text"
			body, _ := json.Marshal(map[string]any{"alt_text": altText})
			url := fmt.Sprintf("/media/%s", medium.ID)

			tests := []apis.ApiScenario{
				{
					Name:            "non-owner cannot update another user's media",
					Method:          http.MethodPatch,
					URL:             url,
					Body:            bytes.NewReader(body),
					ExpectedStatus:  http.StatusForbidden,
					ExpectedContent: []string{`"status":403`},
					TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{otherHeader, "Content-Type: application/json"}
					},
				},
				{
					Name:           "owner can update their own media",
					Method:         http.MethodPatch,
					URL:            url,
					Body:           bytes.NewReader(body),
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{ownerHeader, "Content-Type: application/json"}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.Media
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						require.NotNil(t, result.AltText)
						assert.Equal(t, altText, *result.AltText)
					},
				},
				{
					Name:           "admin can update any user's media",
					Method:         http.MethodPatch,
					URL:            url,
					Body:           bytes.NewReader(body),
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{adminHeader, "Content-Type: application/json"}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.Media
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, medium.ID, result.ID)
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}

// ── DeleteMedia ───────────────────────────────────────────────────────────────

func TestApi_DeleteMedia_Ownership(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			owner := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("del-owner@test.local"), core.UserWithVerifiedNow())
			other := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("del-other@test.local"), core.UserWithVerifiedNow())
			admin := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("del-admin@test.local"),
				core.UserWithVerifiedNow(),
				core.UserWithPermission(shared.PermissionNameAdmin),
			)

			ownerHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, owner.User.Email)
			otherHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, other.User.Email)
			adminHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, admin.User.Email)

			// Helper to create a fresh media record for each sub-test.
			newMedium := func() *models.Medium {
				dto, err := fs.PutFileFromBytes(fsCtx, []byte("delete ownership test"), "delete-test.txt")
				require.NoError(t, err)
				m, err := testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(owner.User.ID, dto))
				require.NoError(t, err)
				return m
			}

			medium := newMedium()
			adminTarget := newMedium()

			tests := []apis.ApiScenario{
				{
					Name:            "non-owner cannot delete another user's media",
					Method:          http.MethodDelete,
					URL:             fmt.Sprintf("/media/%s", medium.ID),
					ExpectedStatus:  http.StatusForbidden,
					ExpectedContent: []string{`"status":403`},
					TestAppFactory:  func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{otherHeader}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						// Record must still exist.
						got, err := app.Adapter().Media().FindMediaByID(ctx, medium.ID)
						require.NoError(t, err)
						assert.NotNil(t, got)
					},
				},
				{
					Name:           "owner can delete their own media",
					Method:         http.MethodDelete,
					URL:            fmt.Sprintf("/media/%s", medium.ID),
					ExpectedStatus: http.StatusNoContent,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{ownerHeader}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						got, err := app.Adapter().Media().FindMediaByID(ctx, medium.ID)
						require.NoError(t, err)
						assert.Nil(t, got)
					},
				},
				{
					Name:           "admin can delete any user's media",
					Method:         http.MethodDelete,
					URL:            fmt.Sprintf("/media/%s", adminTarget.ID),
					ExpectedStatus: http.StatusNoContent,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{adminHeader}
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}

// ── MediaList ─────────────────────────────────────────────────────────────────

func TestApi_MediaList_IsolatedByUser(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			alice := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("alice@test.local"), core.UserWithVerifiedNow())
			bob := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("bob@test.local"), core.UserWithVerifiedNow())
			admin := core.CreateUserWithOptions(t, testApi.App,
				core.UserWithEmail("list-admin@test.local"),
				core.UserWithVerifiedNow(),
				core.UserWithPermission(shared.PermissionNameAdmin),
			)

			aliceHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, alice.User.Email)
			bobHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, bob.User.Email)
			adminHeader, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, admin.User.Email)

			// Upload one file per user.
			aliceDto, err := fs.PutFileFromBytes(fsCtx, []byte("alice file"), "alice.txt")
			require.NoError(t, err)
			_, err = testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(alice.User.ID, aliceDto))
			require.NoError(t, err)

			bobDto, err := fs.PutFileFromBytes(fsCtx, []byte("bob file"), "bob.txt")
			require.NoError(t, err)
			_, err = testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(bob.User.ID, bobDto))
			require.NoError(t, err)

			tests := []apis.ApiScenario{
				{
					Name:           "alice sees only her own file",
					Method:         http.MethodGet,
					URL:            "/media",
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{aliceHeader}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.ApiPaginatedResponse[*apis.Media]
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, int64(1), result.Meta.Total)
						assert.Equal(t, "alice.txt", result.Data[0].OriginalFilename)
					},
				},
				{
					Name:           "bob sees only his own file",
					Method:         http.MethodGet,
					URL:            "/media",
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{bobHeader}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.ApiPaginatedResponse[*apis.Media]
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, int64(1), result.Meta.Total)
						assert.Equal(t, "bob.txt", result.Data[0].OriginalFilename)
					},
				},
				{
					Name:           "admin sees all files",
					Method:         http.MethodGet,
					URL:            "/media",
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{adminHeader}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.ApiPaginatedResponse[*apis.Media]
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, int64(2), result.Meta.Total)
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}

func TestApi_MediaList(t *testing.T) {
	t.Parallel()
	skipContainer(t)

	filesystemtest.WithBucket(t, func(fsCtx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			testApi.App.SetFs(fs)

			user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
			header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

			// Upload two files and persist them.
			for _, name := range []string{"alpha.txt", "beta.txt"} {
				dto, err := fs.PutFileFromBytes(fsCtx, []byte("content-"+name), name)
				require.NoError(t, err)
				_, err = testApi.App.Adapter().Media().CreateMedia(ctx, buildMedium(user.User.ID, dto))
				require.NoError(t, err)
			}

			tests := []apis.ApiScenario{
				{
					Name:           "list media returns all files with public URLs",
					Method:         http.MethodGet,
					URL:            "/media",
					ExpectedStatus: http.StatusOK,
					TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
					BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
						scenario.Headers = []string{header}
					},
					AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
						var result apis.ApiPaginatedResponse[*apis.Media]
						require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						assert.Equal(t, int64(2), result.Meta.Total)
						for _, m := range result.Data {
							assert.NotEmpty(t, m.URL, "every item must have a public URL")
						}
					},
				},
			}
			for _, tt := range tests {
				tt.Test(t)
			}
		})
	})
}
