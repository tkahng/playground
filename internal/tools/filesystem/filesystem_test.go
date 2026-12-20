package filesystem_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/tools/filesystem"
	"github.com/tkahng/playground/internal/tools/filesystem/filesystemtest"
)

// skipIfShort skips the test when -short is passed; MinIO container tests are slow.
func skipIfShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping container test in short mode")
	}
}

func TestFilesystem_PutFileFromBytes(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		content := []byte("hello minio")
		dto, err := fs.PutFileFromBytes(ctx, content, "hello.txt")
		require.NoError(t, err)

		assert.Equal(t, cfg.BucketName, dto.Disk)
		assert.Equal(t, ".txt", dto.Extension)
		assert.Equal(t, int64(len(content)), dto.Size)
		assert.Equal(t, "hello.txt", dto.OriginalName)
		assert.NotEmpty(t, dto.Filename)
		assert.NotEmpty(t, dto.Directory)
		assert.NotEqual(t, dto.ID, "")
	})
}

func TestFilesystem_PutFileFromBytes_Empty(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		_, err := fs.PutFileFromBytes(ctx, []byte{}, "empty.txt")
		assert.Error(t, err, "empty file should be rejected before upload")
	})
}

func TestFilesystem_PutFile(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		content := []byte("raw put content")
		key := "media/raw-test.txt"
		err := fs.PutFile(ctx, cfg.BucketName, key, "text/plain", bytes.NewReader(content))
		require.NoError(t, err)
	})
}

func TestFilesystem_PublicURL(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		content := []byte("public url test content")
		dto, err := fs.PutFileFromBytes(ctx, content, "pub.txt")
		require.NoError(t, err)

		key := dto.Directory + "/" + dto.Filename
		url := fs.PublicURL(key)

		// URL must be exactly PublicBaseURL/key — no signing params.
		assert.Equal(t, cfg.PublicBaseURL+"/"+key, url)

		// File must be reachable without credentials.
		resp, err := http.Get(url) //nolint:noctx
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)

		got, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, content, got)
	})
}

func TestFilesystem_PutFileFromBytes_NoExtension(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		// PNG magic bytes — mime detection should kick in when no ext given.
		png := makePNGBytes()
		dto, err := fs.PutFileFromBytes(ctx, png, "image-no-ext")
		require.NoError(t, err)
		assert.Equal(t, ".png", dto.Extension)
		assert.Contains(t, dto.MimeType, "image/png")
	})
}

func TestFilesystem_MultipleUploads_UniqueKeys(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		content := []byte("same content")
		dto1, err := fs.PutFileFromBytes(ctx, content, "file.txt")
		require.NoError(t, err)

		dto2, err := fs.PutFileFromBytes(ctx, content, "file.txt")
		require.NoError(t, err)

		// Each upload gets a unique UUID-based key even with the same filename.
		assert.NotEqual(t, dto1.Filename, dto2.Filename)
	})
}

func TestFilesystem_DeleteObject(t *testing.T) {
	skipIfShort(t)
	filesystemtest.WithBucket(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		content := []byte("delete me")
		dto, err := fs.PutFileFromBytes(ctx, content, "delete.txt")
		require.NoError(t, err)

		// File should be reachable before deletion.
		resp, err := http.Get(fs.PublicURL(dto.StorageKey)) //nolint:noctx
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)

		// Delete the object.
		require.NoError(t, fs.DeleteObject(ctx, dto.StorageKey))

		// File should no longer be reachable (MinIO returns 403 for public buckets
		// when the object is absent, rather than 404, so we just check != 200).
		resp2, err := http.Get(fs.PublicURL(dto.StorageKey)) //nolint:noctx
		require.NoError(t, err)
		resp2.Body.Close()
		assert.NotEqual(t, http.StatusOK, resp2.StatusCode, "deleted object should not be accessible")
	})
}

func TestFilesystem_ServedContentType(t *testing.T) {
	skipIfShort(t)
	filesystem.WithMinioContainer(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		const binary = "application/octet-stream"
		html := []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
		xmlSvg := append([]byte(`<?xml version="1.0"?>`), svg...)

		pad := func(header string) []byte { return append([]byte(header), make([]byte, 64)...) }

		tests := []struct {
			name     string
			filename string
			content  []byte
			want     string
		}{
			{"png", "image.png", makePNGBytes(), "image/png"},
			{"png without extension", "image", makePNGBytes(), "image/png"},
			{"jpeg", "photo.jpg", []byte("\xFF\xD8\xFF\xE0 jpeg"), "image/jpeg"},
			{"pdf", "doc.pdf", []byte("%PDF-1.7\n"), "application/pdf"},
			{"text", "note.txt", []byte("hello"), "text/plain; charset=utf-8"},
			{"html", "page.html", html, binary},
			{"html without extension", "page", html, binary},
			{"html named as image", "image.png", html, binary},
			{"svg without extension", "icon", svg, binary},
			{"svg", "icon.svg", svg, binary},
			{"svg named as image", "image.png", svg, binary},
			{"svg with xml header", "icon.svg", xmlSvg, binary},
			// Browsers show text/plain as text, so markup in it does not run.
			{"markup seen as text", "page.html", []byte("<img src=x onerror=alert(1)>"), "text/plain; charset=utf-8"},
			{"avif", "a.avif", pad("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf"), "image/avif"},
			{"avif without extension", "a", pad("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf"), "image/avif"},
			{"bmp", "a.bmp", pad("BM"), "image/bmp"},
			{"mov", "a.mov", pad("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  "), "video/quicktime"},
			{"mp4", "a.mp4", pad("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2"), "video/mp4"},
			{"avi", "a.avi", pad("RIFF\x40\x00\x00\x00AVI LIST"), "video/x-msvideo"},
			{"avi without extension", "a", pad("RIFF\x40\x00\x00\x00AVI LIST"), "video/x-msvideo"},
			{"wav", "a.wav", pad("RIFF\x40\x00\x00\x00WAVEfmt "), "audio/wav"},
			{"mp3 with tag", "a.mp3", pad("ID3\x03\x00\x00\x00\x00\x00\x00"), "audio/mpeg"},
			{"mp3 without tag", "a.mp3", pad("\xff\xfb\x90\x00"), "audio/mpeg"},
			{"unknown", "data.bin", []byte{0, 1, 2, 3}, binary},
		}

		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, tt := range tests {
				if r.URL.Query().Get("case") == tt.name {
					// The type claimed by the source must not be trusted.
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.Write(tt.content)
				}
			}
		}))
		defer source.Close()

		servedType := func(t *testing.T, url string) string {
			t.Helper()
			resp, err := http.Get(url) //nolint:noctx
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusOK, resp.StatusCode)
			return resp.Header.Get("Content-Type")
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				dto, err := fs.PutFileFromBytes(ctx, tt.content, tt.filename)
				require.NoError(t, err)
				assert.Equal(t, tt.want, servedType(t, dto.PublicURL))
				assert.Equal(t, tt.want, dto.MimeType, "saved type should match the served type")
			})
			t.Run(tt.name+" from url", func(t *testing.T) {
				query := url.Values{"case": {tt.name}}.Encode()
				dto, err := fs.PutNewFileFromURL(ctx, source.URL+"/"+tt.filename+"?"+query)
				require.NoError(t, err)
				assert.Equal(t, tt.want, servedType(t, dto.PublicURL))
				assert.Equal(t, tt.want, dto.MimeType, "saved type should match the served type")
			})
		}
	})
}

func TestFilesystem_PutNewFileFromURL_Name(t *testing.T) {
	skipIfShort(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(makePNGBytes())
	}))
	defer source.Close()

	filesystem.WithMinioContainer(t, func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig) {
		for path, want := range map[string]string{
			"/a/photo.png?w=200": "photo.png",
			"/":                  "download",
			"":                   "download",
		} {
			dto, err := fs.PutNewFileFromURL(ctx, source.URL+path)
			require.NoError(t, err)
			assert.Equal(t, want, dto.OriginalName)
			assert.Equal(t, ".png", dto.Extension)
		}
	})
}

func TestNewFileSystem_WarnsWithoutPublicBaseURL(t *testing.T) {
	const setting = "STORAGE_PUBLIC_BASE_URL"
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	newWithLogs := func(publicBaseURL string) (filesystem.FileSystem, string) {
		var logs bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		fs, err := filesystem.NewFileSystem(context.Background(), conf.StorageConfig{
			ClientId:      "id",
			ClientSecret:  "secret",
			BucketName:    "bucket",
			EndpointUrl:   "http://localhost:9000",
			Region:        "us-east-1",
			PublicBaseURL: publicBaseURL,
		})
		require.NoError(t, err)
		return fs, logs.String()
	}

	fs, logs := newWithLogs("")
	assert.Contains(t, logs, "level=WARN")
	assert.Contains(t, logs, setting)
	assert.Equal(t, "http://localhost:9000/bucket/media/a.png", fs.PublicURL("media/a.png"))

	_, logs = newWithLogs("https://cdn.example.com")
	assert.NotContains(t, logs, setting)
}

// makePNGBytes returns a minimal valid PNG header followed by padding.
func makePNGBytes() []byte {
	header := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	return append(header, make([]byte, 100)...)
}
