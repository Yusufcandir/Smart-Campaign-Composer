package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"time"
)

// pageDir Dockerfile'ın derlenmiş arayüzü koyduğu klasördür.
const pageDir = "/srv/web"

// pagePolicy yalnızca kendi dosyalarımıza izin verir. Satır içi script çalışmaz; sayfa iframe
// açamaz ve başka bir sayfanın iframe'ine giremez, yoksa onay düğmesine habersiz bastırılabilirdi.
const pagePolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// page derlenmiş arayüzdür.
type page struct {
	dir    fs.FS
	index  []byte
	assets []string // assets/ altındaki dosyalar, adlarında içeriğin hash'i var
}

// loadPage eksik veya yarım klasörde hata verir. API o zaman hiç açılmaz: açılsaydı health check
// sağlıklı derdi ama pazarlamacı 404 görürdü.
func loadPage(dir fs.FS) (*page, error) {
	index, err := fs.ReadFile(dir, "index.html")
	if err != nil {
		return nil, fmt.Errorf("web page missing: %w", err)
	}
	assets, err := fs.Glob(dir, "assets/*")
	if err != nil {
		return nil, err
	}
	if len(assets) == 0 {
		return nil, fmt.Errorf("web page missing: assets: %w", fs.ErrNotExist)
	}
	return &page{dir, index, assets}, nil
}

// register yalnızca var olan adresleri ekler. Bilinmeyen adres sayfayı değil 404 alır.
func (p *page) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", p.open)
	mux.HandleFunc("GET /campaigns/{id}", p.open)
	for _, name := range p.assets {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.ServeFileFS(w, r, p.dir, name)
		})
	}
}

// open sayfayı her açılışta yeniden sordurur. Karşılaştırma tarihle değil içerikle yapılır:
// eski bir imaja dönülünce dosya tarihi geriye gider ve tarayıcı yeni sayfada kalırdı.
func (p *page) open(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(p.index)))
	w.Header().Set("Content-Security-Policy", pagePolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(p.index))
}
