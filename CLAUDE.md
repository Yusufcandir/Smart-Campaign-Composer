# Smart Campaign Composer

Neyin çalıştığı ve kurulum: `README.md`. Neden böyle yapıldığı: `DECISIONS.md`.

## Komutlar

- `docker compose up --build`: uygulamayı başlatır; sayfa ve API `http://localhost:8080`
- `make test`: arayüzün tip kontrolünü ve testlerini, sonra `go vet` ve bütün Go testlerini race detector ile Docker içinde çalıştırır
- `make eval`: gerçek Claude'u hazır brief'lerle ölçer, ücretlidir. Yalnızca geliştirici çalıştırır
- `docker compose down -v`: uygulamayı durdurur ve veritabanını siler

`make` yoksa `Makefile` içindeki `docker compose` komutları sırayla çalıştırılır.

## Yapı

- `cmd/api`, `cmd/worker`, `cmd/provider`: her servisin giriş noktası
- `cmd/api/flow_test.go`: brief'ten gönderimin bitişine kadar uçtan uca test
- `cmd/api/page.go`: derlenmiş arayüzü verir; adresler, saklama süreleri ve Content-Security-Policy
- `cmd/setup`: şemayı ve seed'i kurup çıkar
- `cmd/eval`, `internal/eval`: Claude ölçümü. Brief'ler ve elle yazılmış beklenen sonuçlar `internal/eval/briefs.json`, fiyatlar ve ayarlar `config.go`, rapor `report.go`
- `web`: Vue ve TypeScript arayüzü. `src/api.ts` API istekleri ve olay akışının okunması, `src/BriefForm.vue` brief ve üretim, `src/CampaignPage.vue` kampanyanın önizlemesi, kayıt, kanal kutuları, onay ve silme, `src/SendingPanel.vue` onaydan sonra gönderim durumu ve yenilenmesi, `src/RecentCampaigns.vue` brief sayfasındaki kampanya listesi, `src/EditForm.vue` metin alanları ve sayaç, `src/ConflictView.vue` çakışma ekranı, `src/style.css` bütün renk, yazı boyutu ve boşluk değişkenleri
- `web/src/testdata`: gerçek API cevapları. Go testleri güncel olduklarını denetler, sayfanın testleri onları okur
- `internal/db`: migration'lar ve onları uygulayan kod
- `internal/seed`: sahte kullanıcılar; sınır durumları `edgeCases` listesinde
- `internal/segment`: LLM'in kitle kuralını doğrulama, okunur cümle, alıcı sorgusu ve kuraldaki harcama sınırının ve gereksiz sepetin metinde aranması. Sorgu metni sabittir, içine değer eklenmez
- `internal/message`: şablon doğrulama, isim yerleştirme, SMS ve email sınırları, metindeki oran, bağlantı ve TL tutarlarını bulma
- `internal/llm`: LLM arayüzü, Claude istemcisi ve mock; arayüz tek deneme yapar. System prompt'lar ve JSON şemaları `prompts/` altında
- `internal/generate`: iki çağrı, yeniden deneme, içerik denetimi, sonucun kaydettirilmesi ve `POST /api/generate` olay akışı
- `internal/campaign`: üretilen kampanyanın kaydı, gidecek mesajların özeti, önizleme, düzenleme, onay, silme, mesajların kuyruğa yazılması, gönderim durumu, kampanya listesi ve metriklerin veritabanından okunan kısmı; `/api/campaigns` altındaki endpoint'ler
- `internal/worker`: mesajı hız slotuyla birlikte alma, provider'a tek HTTP isteğiyle gönderme, sonucu yazma, 429'da kanalı durdurma, lease ve süre temizliği; `Run` bunları kapanma sinyaline kadar döngüde çalıştırır
- `internal/provider`: mock provider; testler davranışı `New`'e verilen fonksiyonla sırayla seçer
- `internal/dbtest`: her teste ayrı veritabanı verir
- `internal/metrics`: sabit etiketli sayaçlar ve `GET /metrics` cevabı; sayaçlar sayıldıkları pakettedir
- `internal/service`: ortak health check, HTTP sunucusu ve kapanma
- `docs/gercek-claude-denemeleri`: gerçek Claude denemelerinin ham çıktıları ve saklanan eval raporları; kanıttır, değiştirilmez
- `docs/ekran-goruntuleri`: README'nin başındaki dört ekran görüntüsü, sırayla
- `ai-sessions`: teslim edilen Claude Code oturumlarının maskelenmiş kayıtları ve `README.md`'si; ham kayıtlar ve maskeleme betiği commit edilmeyen `ai-sessions/raw/` altındadır
- `docker-compose.yml`: uygulama; `docker-compose.test.yml`: testler; `docker-compose.eval.yml`: eval

## Kurallar

- Davranış değişirse ilgili doküman aynı commit'te güncellenir. Dokümanlar yalnızca çalışanı anlatır; planlanan şey varmış gibi yazılmaz.
- Tasarım kararını değiştirmeden önce `DECISIONS.md` okunur ve geliştiriciye sorulur.
- `git commit` ve `git push` yalnızca geliştirici tarafından yapılır. Geçmiş yeniden yazılmaz.
- `.env` okunmaz, içeriği yazdırılmaz. Uygulama `.env` olmadan da çalışmalıdır.
- `ai-sessions/raw/` commit edilmez, maskelenmemiş kayıtlar oradadır.
- Şema değişikliği `internal/db/migrations` altında yeni numaralı dosyadır; commit edilmiş migration değiştirilmez.
- İmaj sürümleri tam yazılır, `latest` kullanılmaz.
- Arayüzde paket sürümleri `package.json`'da tam yazılır; paket değişince `package-lock.json` da Node container'ında yenilenip commit edilir. `v-html` ve satır içi script kullanılmaz.
- İmaja yeni bir kaynak klasörü girecekse `.dockerignore` izin listesine eklenir.
- Testler Docker dışında araç ve API key istemez. Gerçek Claude'a isteği yalnızca geliştirici atar.
- Loga brief, üretilen metin, key ve LLM hata metni yazılmaz; hatanın yalnızca türü yazılır.
- Kod İngilizce, yorumlar ve dokümanlar Türkçe yazılır.
