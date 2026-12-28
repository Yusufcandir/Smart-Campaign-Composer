package main

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// built derlenmiş bir arayüz klasörüdür. version hem sayfanın içeriğini hem dosya adını değiştirir.
func built(version string, at time.Time) fstest.MapFS {
	return fstest.MapFS{
		"index.html":                       {Data: []byte("<!doctype html>" + version), ModTime: at},
		"assets/index-" + version + ".js":  {Data: []byte("js"), ModTime: at},
		"assets/index-" + version + ".css": {Data: []byte("css"), ModTime: at},
		"gizli.txt":                        {Data: []byte("gizli"), ModTime: at},
	}
}

func site(t *testing.T, dir fs.FS) http.Handler {
	t.Helper()
	p, err := loadPage(dir)
	if err != nil {
		t.Fatal(err)
	}
	none := func(http.ResponseWriter, *http.Request) {}
	return routes(p, none, none, none, none, none, none, none, none, none, none)
}

func visit(h http.Handler, method, path string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPageAddresses(t *testing.T) {
	h := site(t, built("a1", time.Now()))
	tests := []struct {
		method, path string
		status       int
		contentType  string
	}{
		{"GET", "/", 200, "text/html"},
		{"GET", "/campaigns/12", 200, "text/html"},
		{"HEAD", "/", 200, "text/html"},
		{"GET", "/assets/index-a1.js", 200, "text/javascript"},
		{"GET", "/assets/index-a1.css", 200, "text/css"},
		{"GET", "/yok", 404, "text/plain"},
		{"GET", "/campaigns", 404, "text/plain"},
		{"GET", "/campaigns/", 404, "text/plain"},
		{"GET", "/campaigns/12/yok", 404, "text/plain"},
		{"GET", "/index.html", 404, "text/plain"},
		{"GET", "/gizli.txt", 404, "text/plain"},
		{"GET", "/assets/", 404, "text/plain"}, // dosya listesi görünmez
		{"GET", "/assets/index-eski.js", 404, "text/plain"},
		{"GET", "/assets/..%2findex.html", 404, "text/plain"},
		{"GET", "/api", 404, "text/plain"},
		{"GET", "/api/", 404, "text/plain"},
		{"GET", "/api/yok", 404, "text/plain"},
		{"GET", "/api/campaigns/", 404, "text/plain"},
		{"POST", "/", 405, "text/plain"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := visit(h, tt.method, tt.path)
			if rec.Code != tt.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), tt.contentType) {
				t.Errorf("durum = %d, tür = %q", rec.Code, rec.Header().Get("Content-Type"))
			}
			if html := strings.Contains(rec.Body.String(), "<!doctype"); html != (tt.contentType == "text/html" && tt.method == "GET") {
				t.Errorf("gövde = %s", rec.Body)
			}
			// 404 saklanırsa sonradan gelen dosya bir yıl görünmezdi.
			if rec.Code != 200 && rec.Header().Get("Cache-Control") != "" {
				t.Errorf("hata cevabı saklanıyor: %s", rec.Header().Get("Cache-Control"))
			}
		})
	}
}

// Yeni imajdan sonra eski sayfa kalmamalı; eski imaja dönülünce de.
func TestNewImageReplacesPage(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	old, updated := site(t, built("a1", now)), site(t, built("b2", now.Add(time.Hour)))
	for name, pair := range map[string][2]http.Handler{"yeni imaj": {old, updated}, "eski imaja dönüş": {updated, old}} {
		first := visit(pair[0], "GET", "/")
		if first.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("Cache-Control = %q", first.Header().Get("Cache-Control"))
		}
		// Tarayıcı elindeki sayfayı böyle sorar.
		ask := []string{"If-None-Match", first.Header().Get("ETag")}
		if modified := first.Header().Get("Last-Modified"); modified != "" {
			ask = append(ask, "If-Modified-Since", modified)
		}
		if same := visit(pair[0], "GET", "/", ask...); same.Code != 304 {
			t.Errorf("%s: değişmeyen sayfa = %d", name, same.Code)
		}
		if next := visit(pair[1], "GET", "/", ask...); next.Code != 200 || next.Body.String() == first.Body.String() {
			t.Errorf("%s: durum = %d, gövde = %s", name, next.Code, next.Body)
		}
	}
	if got := visit(old, "GET", "/assets/index-a1.js").Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("dosya Cache-Control = %q", got)
	}
}

func TestPagePolicy(t *testing.T) {
	h := site(t, built("a1", time.Now()))
	for _, path := range []string{"/", "/campaigns/1"} {
		policy := visit(h, "GET", path).Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(policy+";", want+";") {
				t.Errorf("%s: %q yok: %s", path, want, policy)
			}
		}
		// frame-src yazılmadığı için iframe açmak da default-src ile kapalıdır.
		if strings.Contains(policy, "unsafe") || strings.Contains(policy, "frame-src") {
			t.Errorf("%s: gevşek kural: %s", path, policy)
		}
	}
}

// Sayfası olmayan imaj açılmamalı.
func TestMissingPageIsAnError(t *testing.T) {
	noIndex, noAssets := built("a1", time.Now()), built("a1", time.Now())
	delete(noIndex, "index.html")
	delete(noAssets, "assets/index-a1.js")
	delete(noAssets, "assets/index-a1.css")
	for name, dir := range map[string]fs.FS{"klasör boş": fstest.MapFS{}, "index.html yok": noIndex, "assets yok": noAssets} {
		if p, err := loadPage(dir); p != nil || !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "web page missing") {
			t.Errorf("%s: sayfa %v, hata %v", name, p, err)
		}
	}
}
