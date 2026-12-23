package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexMarker = `<div id="root">`

func testFS(indexHTML string) fstest.MapFS {
	return fstest.MapFS{
		"index.html":             {Data: []byte(indexHTML)},
		"assets/index-abc123.js": {Data: []byte("console.log('dubarr');")},
		"favicon-32.png":         {Data: []byte{0x89, 'P', 'N', 'G'}},
	}
}

func newTestHandler(t *testing.T, indexHTML string) http.Handler {
	t.Helper()
	h, err := New(testFS(indexHTML))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func TestIndexAndDeepLinksServeSPADocument(t *testing.T) {
	h := newTestHandler(t, indexMarker)
	for _, p := range []string{"/", "/vault", "/library/radarr/12", "/index.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s Content-Type = %q, want text/html", p, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", p, cc)
		}
		etag := rec.Header().Get("ETag")
		if len(etag) < 3 || etag[0] != '"' || etag[len(etag)-1] != '"' {
			t.Errorf("GET %s ETag = %q, want a quoted strong ETag", p, etag)
		}
		if !strings.Contains(rec.Body.String(), indexMarker) {
			t.Errorf("GET %s body missing index marker: %q", p, rec.Body.String())
		}
	}
}

func TestIndexETagRevalidation(t *testing.T) {
	h := newTestHandler(t, indexMarker)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("GET / returned no ETag")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("conditional GET / = %d, want 304", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("304 body = %q, want empty", rec.Body.String())
	}
	if got := rec.Header().Get("ETag"); got != etag {
		t.Errorf("304 ETag = %q, want %q", got, etag)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("304 Cache-Control = %q, want no-cache", cc)
	}

	other := newTestHandler(t, `<div id="root">changed</div>`)
	rec = httptest.NewRecorder()
	other.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("ETag"); got == etag {
		t.Errorf("ETag did not change with different index bytes: %q", got)
	}
}

func TestHashedAssetServesImmutable(t *testing.T) {
	h := newTestHandler(t, indexMarker)
	for _, p := range []string{"/assets/index-abc123.js", "/assets/index-abc123.js?v=1"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
		if got, want := rec.Body.String(), "console.log('dubarr');"; got != want {
			t.Errorf("GET %s body = %q, want %q", p, got, want)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Errorf("GET %s Content-Type = %q, want javascript", p, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Errorf("GET %s Cache-Control = %q, want immutable", p, cc)
		}
	}
}

func TestMissingAssetsAndFilesAre404(t *testing.T) {
	h := newTestHandler(t, indexMarker)
	paths := []string{
		"/assets/index-oldhash.js",
		"/assets/index-oldhash.js?v=1",
		"/assets/missing",
		"/assets",
		"/assets/",
		"/favicon-missing.png",
		"/index-old.js",
		"/api",
		"/api/nope",
	}
	for _, p := range paths {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s Content-Type = %q, want non-HTML", p, ct)
		}
		if strings.Contains(rec.Body.String(), indexMarker) {
			t.Errorf("GET %s returned the index marker for a missing path", p)
		}
	}
}

func TestRootFilesStillServe(t *testing.T) {
	h := newTestHandler(t, indexMarker)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/favicon-32.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /favicon-32.png = %d, want 200", rec.Code)
	}
	if got, want := rec.Body.String(), string([]byte{0x89, 'P', 'N', 'G'}); got != want {
		t.Errorf("GET /favicon-32.png body = %q, want %q", got, want)
	}
}

func TestHeadIndexHasHeadersAndNoBody(t *testing.T) {
	h := newTestHandler(t, indexMarker)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD / = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("HEAD / Content-Type = %q, want text/html", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("HEAD / Cache-Control = %q, want no-cache", cc)
	}
	if rec.Header().Get("ETag") == "" {
		t.Error("HEAD / returned no ETag")
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD / body = %q, want empty", rec.Body.String())
	}
}

func TestNewRequiresIndex(t *testing.T) {
	if _, err := New(fstest.MapFS{}); err == nil {
		t.Fatal("New without index.html = nil error, want error")
	}
	var _ fs.FS = fstest.MapFS{}
}
