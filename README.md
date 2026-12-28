# Smart Campaign Composer

Pazarlamacının doğal dille yazdığı kampanya isteğini hedef kitleye, SMS ve email içeriğine çeviren; onaydan sonra gönderip durumunu izleyen bir uygulama.

**Bugünkü durum:** Brief'ten hedef kitle, SMS ve email metni üretilir; API key varsa Claude, yoksa hazır örneklerle çalışan mock LLM kullanılır. Pazarlamacı önizlemede metni ve kanalları değiştirir, sonra onaylar. Mesajlar kuyruktan mock provider'a gönderilir ve durumları aynı sayfada izlenir; gerçek SMS veya email gitmez. Tasarım kararları [DECISIONS.md](DECISIONS.md) dosyasında.

### Ekran görüntüleri

28 Aralık 2026'da gerçek Claude ile alınmış, seçilmiş örneklerdir; aynı günkü son prompt düzeltmesinden önceye aittir. Başarı oranları [ölçüm bölümündedir](#doğruluk-ölçümü-eval).

**1. Brief:** Pazarlamacı isteğini yazar; altta önceki kampanyalar durumlarıyla listelenir.

![Brief sayfası: "Bütün kullanıcılara yeni sezon ürünlerimizi duyur." yazılı metin kutusu, "Kampanya üret" düğmesi ve kampanya listesi](docs/ekran-goruntuleri/1-brief.png)

**2. Önizleme:** Case'in brief'inden seçilen kitle, kanal başına kişi sayısı ve gidecek metinler onaydan önce görünür.

![Kampanya 23 önizlemesi: İstanbul'daki 436 kişilik kitle, %30 indirimli SMS ve email metni, "Onayla ve 699 mesajı gönder" düğmesi](docs/ekran-goruntuleri/2-onizleme.png)

**3. Gönderim:** Başka bir kampanyada mesajların neredeyse tamamı gitmiş, bir SMS yeniden denenmek üzere bekliyor.

![Kampanya 20 gönderiliyor: 2.197 SMS'in 2.196'sı ve 2.354 email'in tamamı gönderilmiş, 1 SMS yaklaşık 1 dakika sonra yeniden denenecek](docs/ekran-goruntuleri/3-gonderim.png)

**4. Sonuç:** Aynı kampanya bitmiş, bütün mesajlar gönderilmiş.

![Kampanya 20 gönderildi: 2.197 SMS ve 2.354 email'in tamamı gönderilmiş, başarısız veya sonucu belirsiz mesaj yok](docs/ekran-goruntuleri/4-sonuc.png)

## Kurulum

Gereken: Docker ve Docker Compose (5.8.1 ile denendi). Node, Go, `.env` dosyası ve API key gerekmez. İlk derleme imajları ve paketleri indirmek için internet ister.

```sh
docker compose up --build
```

Sayfa: <http://localhost:8080>

Kontrol:

```sh
curl http://localhost:8080/healthz
```

Beklenen yanıt `{"status":"ok"}`. 8080 portu doluysa servis başlamaz.

Durdurmak için `docker compose down`, veritabanını da silmek için `docker compose down -v`.

### Claude ile çalıştırma

Key yoksa mock LLM çalışır ve hiç ücret oluşmaz. Gerçek Claude için `.env.example` dosyasını `.env` adıyla kopyala, key'i içine yaz ve uygulamayı yeniden başlat.

| Değişken | Boşsa |
|---|---|
| `ANTHROPIC_API_KEY` | Mock LLM |
| `LLM_MODEL` | `claude-haiku-5-5` |

- **Terminaldeki key önceliklidir.** `ANTHROPIC_API_KEY` terminalde tanımlıysa Compose onu `.env`'den önce kullanır ve uygulama gerçek Claude'u çağırır. `.env` hiç olmasa da böyledir. Hangisinin seçildiği `docker compose logs api` çıktısındaki `llm selected` satırında yazar.
- **Yanlış key'de mock'a geçilmez.** Üretim, key'i ve harcama sınırını kontrol etmeni söyleyen bir hatayla biter.
- **Key'i ekrana yazdırabilen komutlar:** `docker compose config` ve `docker inspect`. Çıktılarını paylaşma.

`LLM_MODEL` ile seçilen model `effort` ayarını ve JSON şemasını desteklemelidir.

Her Claude çağrısı loga tek satır yazar: hangi çağrı, model, süre, token sayıları, bitiş nedeni ve istek kimliği. Brief, üretilen metin ve key loga yazılmaz; hataların da yalnızca türü yazılır.

### Gerçek Claude denemesi

25 Aralık 2026'da `claude-haiku-5-5` ile üç deneme yapıldı. Tablodaki sayılar beklenen sonucu veren denemelerdir; her brief'in beklenen sonucu (çalışmalı veya durmalı) dosyalarda yazar.

| Deneme | Case'in brief'i | Diğer brief'ler | Sonra ne değişti |
|---|---|---|---|
| [1](docs/gercek-claude-denemeleri/deneme-1.txt) | 0/1 | 9/9 | "Samimi ama kısa olsun" desteklenmeyen istek sayılmıştı. İstekler türlere ayrıldı, ton ve uzunluk artık durdurmuyor |
| [2](docs/gercek-claude-denemeleri/deneme-2.txt) | 5/10 | 14/18 | "gönder" fiili desteklenmeyen istek sayılmıştı. Prompt netleştirildi, segment çağrısının `effort` ayarı `high` oldu |
| [3](docs/gercek-claude-denemeleri/deneme-3.txt) | 20/20 | 22/22 | - |

- **İkinci denemedeki 4 fark modelin hatası değildir.** Trabzon ve Mersin için kural doğru üretildi, ama seed'de bu şehirlerden kimse olmadığı için kitle 0 kişi çıktı ve üretim durdu.
- **20/20 hatanın bittiğini kanıtlamaz.** Örnek küçük ve model aynı brief'e her seferinde aynı yanıtı vermiyor. Prompt ve `effort` birlikte değişti, hangisinin ne kadar etkili olduğu bilinmiyor.
- **Üçüncü denemede kalan sorunlar:** 32 üretimin 8'inde ton veya indirim gibi metin istekleri için gereksiz uyarı çıktı. Bazı emailler müşteriye davranışını söyledi ("Bir süredir alışverişinizi tamamlamadınız").

Üç denemedeki 126 çağrı, loglardaki token sayılarına ve liste fiyatına göre toplam yaklaşık 0,07 dolar tuttu.

### Doğruluk ölçümü (eval)

`make eval` gerçek Claude'u 38 hazır brief'le dener ve Türkçe bir rapor yazar. **Ücretlidir** ve `.env` içinde key ister; key yoksa mock'a geçmez, hatayla durur.

```sh
make eval
```

`make` yoksa aynı komutlar:

```sh
docker compose -p campaign-eval -f docker-compose.eval.yml down -v
docker compose -p campaign-eval -f docker-compose.eval.yml build
docker compose -p campaign-eval -f docker-compose.eval.yml run --rm eval
docker compose -p campaign-eval -f docker-compose.eval.yml down -v
```

Uygulamadan ayrı, geçici bir veritabanı kullanır; uygulama açıkken de çalışır. Rapor `eval-raporlari/` klasörüne yazılır, bu klasör commit edilmez. Eval hatayla veya Ctrl+C ile biterse veritabanı container'ı açık kalır, son komut kapatır.

| Ayar | Varsayılan | Anlamı |
|---|---|---|
| `EVAL_REPEAT` | 1 | Her brief'in kaç kez deneneceği, en çok 50 |
| `EVAL_SEGMENT_EFFORT` | `high` | Kitle çağrısının effort ayarı: `low`, `medium`, `high` |
| `EVAL_CONTENT_EFFORT` | `medium` | Metin çağrısının effort ayarı |
| `EVAL_MAX_COST` | 0.25 | Dolar olarak maliyet sınırı |
| `EVAL_BRIEFS` | hepsi | Virgülle ayrılmış brief adları, örneğin `case,veya` |

Ayar komuta eklenir. Effort ayarları yalnızca eval'i etkiler, uygulamanınki değişmez:

```sh
make eval EVAL_REPEAT=5 EVAL_SEGMENT_EFFORT=medium
```

`make` olmadan: `docker compose -p campaign-eval -f docker-compose.eval.yml run --rm -e EVAL_REPEAT=5 -e EVAL_SEGMENT_EFFORT=medium eval`

- **Maliyet:** Başlamadan çağrı sayısını ve tahmini maliyeti yazar. Varsayılan model ve ayarlarla her tekrar yaklaşık 65 çağrı ve 0,039 dolardır; tahmin üçüncü denemenin token ortalamalarına dayanır. Sıradaki deneme en pahalı hâliyle sınırı aşabilecekse durur, o ana kadarki sonuç raporda kalır.
- **Brief'ler ve beklenen sonuçlar** [internal/eval/briefs.json](internal/eval/briefs.json) içindedir. Beklenen kurallar elle yazılmıştır.
- **Ölçülenler:** Claude'un kuralının seçtiği kişilerle beklenen kişiler (eksik ve fazla sayısı), durması gereken brief'te durma ve türü, gereksiz uyarı, brief'teki oran ve bağlantıların metinlerde olması, brief'te olmayanlar, kitle tutarının ilk çıktıda ve gösterilen metinde geçmesi, teklif tutarının SMS'te veya email'de eksik olması, sepetine ürün ekleyenlere giden metinlerde sepetten söz edilmemesi, "kaçırma" veya "kaçırmayın" yazılması, "seni bekliyor" veya "sizi bekliyor" yazılması, SMS sınırı ve ikinci denemeler.
- **Ölçülmeyen:** Hitap, üslup ve anlam. Metinler rapora yazılır, onları insan okur.

27 ve 28 Aralık 2026'da `claude-haiku-5-5` ile brief'lerin tamamı beş kez ölçüldü, her brief 5 kez denendi. İlk üç ölçümde kitle prompt'u aynıydı, son iki ölçümden önce değişti. Tabloda en yeni ölçüm üsttedir, saatler UTC'dir:

| Metin prompt'u | Kitle prompt'u | Kitle effort'u | Brief | Doğru sonuç | Gereksiz uyarı | Maliyet | Rapor |
|---|---|---|---|---|---|---|---|
| Şimdiki (`5e123cfc07e1`) | Şimdiki (`b5a050e71d53`) | `high` | 38 | 189/190 | 3/129 | 0,22 $ | [28 Aralık 12:33](docs/gercek-claude-denemeleri/20261228-123355-claude-haiku-5-5-high-medium.md) |
| Üçüncü (`891538678c7e`) | İkinci (`f6e548814c97`) | `high` | 34 | 170/170 | 9/115 | 0,19 $ | [27 Aralık 23:00](docs/gercek-claude-denemeleri/20261227-230000-claude-haiku-5-5-high-medium.md) |
| İkinci (`ce9ebca00915`) | İlk (`e38dd6ec1058`) | `high` | 31 | 155/155 | 9/100 | 0,17 $ | [27 Aralık 21:19](docs/gercek-claude-denemeleri/20261227-211933-claude-haiku-5-5-high-medium.md) |
| İlk (`610e3862f48f`) | İlk (`e38dd6ec1058`) | `high` | 31 | 155/155 | 10/100 | 0,15 $ | [27 Aralık 20:14](docs/gercek-claude-denemeleri/20261227-201401-claude-haiku-5-5-high-medium.md) |
| İlk (`610e3862f48f`) | İlk (`e38dd6ec1058`) | `medium` | 31 | 152/155 | 26/97 | 0,14 $ | [27 Aralık 20:29](docs/gercek-claude-denemeleri/20261227-202955-claude-haiku-5-5-medium-medium.md) |

- **Uygulama ilk satırdaki ayarla ve prompt'larla çalışır.** Parantezdeki değer raporda yazan prompt özetidir (hash). Bu ölçüm [sepet denetiminden](DECISIONS.md#gereksiz-sepet) önce yapıldı, prompt'lar ondan sonra değişmedi.
- **Son ölçümde eksik olan 1 deneme yanlış kitle değildir.** `magaza-ilcede` 3'te iki çağrı da tamamlanamadı ve uygulama hata gösterdi. Nedeni raporda yazmıyor.
- **Ara ölçüm:** Metin prompt'unun kitle cümlesi eklenen ilk hali (`cab5c8876bfc`) yalnızca 4 brief ve 10'ar denemeyle [ölçüldü](docs/gercek-claude-denemeleri/20261227-222433-claude-haiku-5-5-high-medium.md): doğru sonuç 37/40. Kalan 3 deneme `ayni-tutar` brief'inde boşuna durdu. İki prompt bu sonuca göre [düzeltildi](DECISIONS.md#kitle-tutarı); ikinci satır düzeltilmiş halleridir.
- **Doğru sonuç metni ölçmez:** çalışması gereken brief'te doğru kitlenin seçildiğini, durması gerekende doğru türle durulduğunu sayar. Metin prompt'unun etkisi ve kalan kusurlar [DECISIONS.md](DECISIONS.md#hitap-ve-kitle-bilgisi) içindedir.
- **`medium`'daki üç hata** case'in brief'inde çıktı: "gönder" gönderim zamanı sayıldı. Kitle çağrısı bu yüzden `high` kullanır.

### Seed verisi

İlk açılışta 3.000 sahte kullanıcı ve alışveriş geçmişleri yüklenir. Emailler `@example.com`, telefonlar geçersiz `+90 000` alan kodunu kullanır. Tekrar açmak veriyi çoğaltmaz.

**Kitle 0 kişi çıkarsa** önce bu iki sınıra bakın:

- **Şehirler:** Kullanıcılar yalnızca şu 10 şehirdedir: İstanbul, Ankara, İzmir, Bursa, Antalya, Adana, Konya, Şanlıurfa, Gaziantep, Eskişehir. Başka bir il yazılırsa kural doğru kurulur ama kimse bulunmaz.
- **Toplam harcama:** Alışveriş yapan herkesin tek alışverişi vardır, toplam harcaması 50 ile 5.000 TL arasındadır. "5.000 TL üzeri harcayanlar" kimseyi bulmaz.

**30 gün sınırı:** Tarihler ilk kurulum anına göre hesaplanır. "Son 30 gün" kullanan kitleler günler geçtikçe küçülür ve kurulumdan 30 gün sonra boşalır. Veriyi yenilemek için veritabanını silip yeniden başlat:

```sh
docker compose down -v
docker compose up --build
```

## Test

```sh
make test
```

Docker ve `make` dışında bir şey gerekmez; testler gerçek Claude'u çağırmaz, sahte bir sunucu kullanır. Go testleri container içinde, uygulamadan ayrı ve geçici bir PostgreSQL'e karşı çalışır. Arayüzün tip kontrolü ve testleri ayrı bir Node container'ında çalışır. Biri kalırsa `make test` durur ve hata koduyla biter.

## Mimari

| Servis | Bugün yaptığı |
|---|---|
| `api` | Arayüz (`/` ve `/campaigns/{id}`), `GET /api/config`, `POST /api/generate`, `GET /api/campaigns`, `GET /api/campaigns/{id}`, `POST /api/campaigns/{id}/versions`, `POST /api/campaigns/{id}/approve`, `GET /api/campaigns/{id}/status`, `GET /metrics` (aşağıda) ve `GET /healthz`; son ikisi veritabanına ulaşamazsa 503 döner. Dışarıya açık tek servis, yalnızca `127.0.0.1` |
| `worker` | Onaylanan mesajları kuyruktan alıp provider'a gönderir ([Gönderim](#gönderim)). Birden fazla kopyası birlikte çalışabilir. Aynı health check ve [`GET /metrics`](#metrikler), yalnızca Docker ağı içinde |
| `provider` | Mock SMS/email provider, yalnızca Docker ağı içinde |
| `setup` | Şemayı ve seed verisini kurup çıkar; `api` ve `worker` onu bekler |
| `postgres` | PostgreSQL 17, veriler `pgdata` volume'unda |

Go servisleri tek imajı paylaşır. Arayüz (`web/`, Vue ve TypeScript) imaj kurulurken derlenir; imajda yalnızca derlenmiş dosyalar vardır, Node yoktur.

### Sayfa

- `/` brief formudur. Mock LLM çalışıyorsa hazır brief'ler listelenir; bilerek hata veren örnek ayrı durur.
- Hazır brief'lerin altında kampanyalar yeniden eskiye, brief'in başı ve durumuyla kendi içinde kayan bir kutuda listelenir. İlk 20'si gelir, kutunun sonundaki "Daha eskileri göster" 20'şer ekler. Liste sayfa açılınca ve kampanyadan dönünce okunur, kendiliğinden yenilenmez. Kampanya yoksa bölüm görünmez.
- Üretim bitince adres `/campaigns/{id}` olur ve önizleme görünür. Tarayıcının geri düğmesi brief'e döner. Sayfa yenilenince ve link başka sekmede açılınca aynı önizleme görünür.
- Kampanya sayfasında mesajlar solda; kitle, kanallar ve onay sağdaki panelde durur. Dar ekranda onay düğmesi ekranın altına yapışır, metin düzenlenirken yapışmaz.
- Önizlemede ismi olan ilk alıcının metni, en uzun metin ve varsa ismi olmayanların metni iki kanal için birlikte seçilir. Uzunluklar ve SMS parça sayısı "Uzunluk ve isim ayrıntıları"na basınca açılır; aşılan sınır, uyarılar ve onay engelleri hep görünür. Onaylanmış kampanyada gönderim durumu, onay zamanı ve onaylanan metinler görünür.
- "Düzenle" SMS metnini, email konusunu ve email metnini kendi kutularının içinde yazılabilir yapar; sayaç en uzun isimle kaç karakter olduğunu yazar. Sınırı aşan metin kaydedilir ama kampanya onaylanamaz. Kaydedilmemiş değişiklik varken sayfadan çıkmak onay ister.
- Kanal kutusu basınca kaydeder. Son açık kanal kapatılamaz, metin düzenlenirken kutular kapalıdır. Kapalı kanalın metni salt okunur görünür ve kanal açılınca aynı metinle döner.
- Kampanya bu sırada başka yerde değiştirildiyse iki metin yan yana gösterilir, farklı alanlar işaretlenir ve biri seçilir; onaylandıysa onaylanan versiyon gösterilir.
- Kaydın cevabı 10 saniye içinde gelmezse sayfa kampanyayı yeniden okur ve değişikliğin kaydedilip kaydedilmediğini söyler.
- Onay düğmesi gidecek mesaj sayısını yazar ve ekrandaki versiyonu onaylar; ayrıca soru sorulmaz. Onay engeli varken, metin düzenlenirken, değişiklik kaydedilirken ve çakışma ekranında kapalıdır, nedeni altında yazar.
- Onaydan sonra sayfa yenilenmeden gönderim görünür: kanal başına ilerleme çubuğu, bekleyen, tekrar denenecek, başarısız ve sonucu belirsiz mesaj sayısı. Etiket "Sırada", "Gönderiliyor", "Gönderildi" veya sorunlu mesaj varsa "Bitti" yazar. Aynı ekran kampanyanın linki açılınca da gelir; dar ekranda mesajların üstündedir.
- Gönderim sürerken sayılar, son cevaptan 1 saniye sonra yeniden sorulur. Bağlantı koparsa son sayılar ve saati kalır, 2, 5 ve 10 saniye arayla yeniden denenir. Sekme arka plandayken sorulmaz, gönderim worker'da sürer.
- Onaydan önce kampanya başka yerde değiştiyse son versiyon gösterilir. Kitle değiştiyse eski ve yeni kişi sayısı ile "Kitleyi yenile" düğmesi çıkar. İkisinde de onay kendiliğinden gönderilmez, düğmeye yeniden basılır.
- Onayın cevabı 10 saniye içinde gelmezse sayfa kampanyayı yeniden okur ve sonucu yazar.
- "Kampanyayı sil" düğmesi yalnızca onaylanmamış kampanyada, metin düzenlenmiyorken görünür. Geri alınamayacağını söyleyip onay ister, silince brief sayfasına döner. Kampanya bu sırada başka yerde değiştirildiyse veya onaylandıysa silinmez; bu yazar ve son versiyon gösterilir.
- Açık duran kampanya başka yerde silindiyse silme, onay veya kayıt denenince bu yazar. Düzenlenen metin kopyalanabilsin diye ekranda kalır.
- Metin üretilirken yeniden yazıldıysa sonuçta bu ve ilk metindeki sorun yazar. İkinci metinde de sorun varsa ayrıca uyarı görünür. Sebep kaydedilmez, sayfa yenilenince kaybolur.
- Yazılan brief aynı sekmede sayfa yenilense de kalır, üretim kendiliğinden başlamaz. Üretim sürerken sayfa yenilenir veya kapatılırsa üretim durur.
- Bağlantı koparsa veya sunucudan 90 saniye hiç olay gelmezse hata görünür, brief kutuda kalır.
- Kampanya yoksa, adresteki numara geçersizse, sunucu hata verirse veya 10 saniye içinde cevap vermezse her biri için ayrı bir hata görünür.
- `/` ve `/campaigns/{id}` için sunucu aynı dosyayı verir. Başka adresler, `/api` altındaki bilinmeyenler dahil, düz metin 404 alır.
- Sayfa her açılışta sunucuya yeniden sorulur, değişmediyse 304 döner. Adında hash olan dosyalar tarayıcıda bir yıl saklanır.
- `/api/config` 5 saniye içinde cevap vermezse veya cevap bozuksa sayfa bunu söyler ve "Yeniden dene" düğmesi gösterir.
- İmajda sayfa dosyaları yoksa API başlamaz, log'a `web page missing` yazar.

### Kampanya metni üretme

`POST /api/generate`, `{"brief": "..."}` alır ve sonucu olay akışı (SSE) olarak döner. Brief boşsa veya 2.000 karakterden uzunsa stream başlamadan 400 ve `{"code": "bad_request", "message": "..."}` döner. Baştaki ve sondaki boşluklar sayılmaz, emoji 1 karakterdir. Başka bir sitenin sayfasından gelen istek 403 alır.

```sh
curl -N http://localhost:8080/api/generate -d '{"brief": "Son 60 günde alışveriş yapmayan kullanıcıları %20 indirimle geri çağır."}'
```

Windows PowerShell tırnakları ve Türkçe harfleri bozduğu için brief dosyadan gönderilir:

```powershell
[IO.File]::WriteAllText("$env:TEMP\brief.json", '{"brief": "Son 60 günde alışveriş yapmayan kullanıcıları %20 indirimle geri çağır."}')
curl.exe -N http://localhost:8080/api/generate --data-binary "@$env:TEMP\brief.json"
```

| Olay | Anlamı |
|---|---|
| `start` | Kullanılan model. `mock` ise metinler hazır örnektir, Claude çağrılmaz |
| `segment` | Okunur kitle cümlesi; toplam, SMS alacak ve email alacak kişi sayısı; kitle seçiminde kullanılmayan istekler varsa uyarı |
| `text` | Bir alanın taslağına eklenecek parça |
| `reset` | Taslak silinmeli, yeniden deneniyor. `reason` o anda gösterilen cümle, `problem` yalnızca sebeptir. `note` aynı sebebin geçmiş zamanlı hâlidir, üretim bitince gösterilir |
| `content` | Doğrulanmış son metinler, uyarılar ve kaydedilen kampanyanın kimliği (`campaign_id`, `version_id`). Taslağın yerine geçer |
| `error` | Üretim başarısız, taslak silinmeli. Mock brief'i tanımadıysa `examples` listesi de gelir, biçimi `/api/config` ile aynıdır |

Son olay her zaman `content` veya `error`'dur; ikisi de gelmeden biten akış bağlantının koptuğunu gösterir.

**Mock LLM** yalnızca hazır brief'lerle çalışır. Listeyi ve çalışan modeli görmek için:

```sh
curl http://localhost:8080/api/config
```

| Alan | Anlamı |
|---|---|
| `model` | `mock` veya Claude modelinin adı |
| `examples` | Mock'un tanıdığı brief'ler, `{"brief": "...", "unsupported": false}` biçiminde. `unsupported` `true` ise brief desteklenmeyen bir istek içerir ve bilerek hata verir. Claude çalışıyorsa boş liste |

### Kampanya önizlemesi

Başarılı üretim kaydedilir; yarıda kalan veya başarısız olan kaydedilmez. Kaydı ve önizlemesini okumak için:

```sh
curl http://localhost:8080/api/campaigns/1
```

| Alan | Anlamı |
|---|---|
| `approved` | Onaylanmadıysa `null`; onaylandıysa versiyon, onay zamanı ve kuyruğa yazılan mesaj sayısı |
| `preview` | Onaylandıysa `null`, çünkü mesajlar artık sabittir |
| `version` | Kaydedilen metinler, kitlenin hesaplandığı an ve o andaki kişi sayısı |
| `preview.recipients`, `messages`, `sms`, `email` | **Bugünkü** kitlede kişi ve mesaj sayısı, en uzun metin, sınırı aşan kişi, yedek hitap görecek kişi, SMS parça sayısı |
| `version.audience` | Okunur kitle cümlesi; onaydan sonra da gelir |
| `preview.limits` | SMS, email konusu ve email gövdesi için `limit` (karakter sınırı) ve `longest_name` (metne yerleşen en uzun ismin uzunluğu, yedek hitap dahil). Kapalı kanalda da doludur |
| `preview.examples` | Her kanal için ismi olan ilk alıcının metni (`first`), en uzun metin (`longest`) ve yedek hitaplı metin (`fallback`). Kimsenin kullanılabilir ismi yoksa `first`, yedek hitap gören yoksa `fallback` gelmez |
| `preview.everyone` | `true` ise kitle koşulu yoktur, bütün kullanıcılar seçilmiştir. `warnings` bunu tekrarlamaz |
| `preview.current` | `false` ise kitle kayıttan sonra değişmiştir, önizleme yenilenmelidir |
| `preview.warnings` | Dikkat edilmesi gerekenler |
| `preview.blockers`, `approvable` | Kampanyanın onaylanmasına engel olan durumlar; yoksa `approvable` `true` olur. |

Kampanya yoksa 404 döner. Telefon ve email adresleri cevapta bulunmaz, örnek metinlerde isim geçer.

Bir metnin en uzun hâli, kaydetmeden `limits` ile hesaplanır: `{{first_name}}` dışındaki karakterler + `{{first_name}}` sayısı × `longest_name`. Karakter UTF-16 birimidir, JavaScript'in `length` değeriyle aynıdır. Kanalda mesaj alacak kimse yoksa `longest_name` 0'dır.

### Düzenleme ve yenileme

Metin veya kanal değişikliği yeni bir versiyon oluşturur. `base_version_id`, önizlemedeki `version.id` değeridir:

```sh
curl http://localhost:8080/api/campaigns/1/versions \
  -d '{"base_version_id": 1, "sms": {"body": "Merhaba {{first_name}}, sepetinde %30 indirim var!"}, "email": null}'
```

- `null` kanalı kapatır, metni saklanır. Açık email için `{"subject": "...", "body": "..."}` yazılır. İki alan da istekte bulunmalıdır.
- Kitle değiştiyse aynı metin ve kanallar yeniden gönderilir; yeni versiyon güncel kitleyle hesaplanır.
- Brief ve kitle değiştirilemez, bunun için yeni kampanya üretilir.

Başarılı istek 201 ile yeni versiyonu ve önizlemesini döner, cevap `GET` ile aynı biçimdedir. Hatalar `{"code": "...", "message": "..."}` biçimindedir:

| Durum | `code` | Neden |
|---|---|---|
| 400 | `bad_request` | JSON bozuk, alan eksik veya bilinmeyen alan var |
| 404 | `not_found` | Kampanya yok |
| 409 | `stale_version` | Daha yeni bir versiyon var |
| 409 | `already_approved` | Kampanya onaylanmış |
| 413 | `too_large` | İstek 64 KB'tan büyük |
| 422 | `invalid_content` | Metin geçersiz veya iki kanal da kapalı. `fields` hangi alanda ne sorun olduğunu yazar |

Karakter sınırını aşan metin kaydedilir ama `preview.blockers` içinde engel olarak görünür. Brief'te olmayan oran ve bağlantı ile metne yazılan kitle tutarı ("toplam 4.000 TL harcayanlara" içindeki 4.000 TL) yalnızca uyarı verir. Kitle ve brief sepetten söz etmediği halde metinde "sepet" geçmesi de böyledir.

### Onay

Önizlemede görülen versiyon onaylanır. Mesajlar kişi ve kanal başına bir satır olarak kuyruğa yazılır ve worker göndermeye hemen başlar:

```sh
curl http://localhost:8080/api/campaigns/1/approve -d '{"version_id": 1}'
```

```json
{"campaign_id": 1, "version_id": 1, "approved_at": "2026-12-25T12:08:22.797241Z", "messages": 735}
```

Aynı istek tekrarlanırsa aynı cevap döner, mesajlar ikinci kez yazılmaz. 400, 404 ve 413 düzenlemedeki gibidir. Diğer hatalarda hiçbir mesaj yazılmaz:

| Durum | `code` | Neden |
|---|---|---|
| 409 | `stale_version` | Daha yeni bir versiyon var |
| 409 | `audience_changed` | Kitle önizlemeden sonra değişmiş. `recipients` bugünkü kişi sayısıdır; önizleme yenilenip yeni versiyon onaylanır |
| 409 | `already_approved` | Kampanya başka bir versiyonla onaylanmış |
| 422 | `not_approvable` | Metin sınırı aşıyor veya ulaşılabilen kimse yok. Nedenler `blockers` içindedir |

### Silme

Onaylanmamış kampanya bütün versiyonlarıyla kalıcı olarak silinir. `version_id`, önizlemede görülen `version.id` değeridir:

```sh
curl -X DELETE "http://localhost:8080/api/campaigns/1?version_id=1"
```

Başarılı istek 204 ile boş cevap döner. Hatalar:

| Durum | `code` | Neden |
|---|---|---|
| 400 | `bad_request` | `version_id` eksik veya geçersiz |
| 404 | `not_found` | Kampanya yok veya zaten silinmiş |
| 409 | `stale_version` | Daha yeni bir versiyon var; hiçbir versiyon silinmez |
| 409 | `already_approved` | Kampanya onaylanmış; gönderim kaydı ona bağlı olduğu için silinmez |

Silinen kampanyaya aynı anda gelen onay veya düzenleme 404 alır, hiçbir şey yazmaz.

### Gönderim

Worker mesajları kuyruktan alır, provider'a gönderir ve sonucu yazar. SMS ve email birbirini beklemez. Kanal başına herhangi bir 1 saniyede en fazla 100 istek çıkar; bu sınır bütün worker'lar için ortaktır.

| `messages.status` | Anlamı |
|---|---|
| `pending` | Sırada veya tekrar denenecek |
| `sending` | Bir worker'ın elinde |
| `sent` | Provider kabul etti |
| `failed` | Provider kesin reddetti (429 dışındaki 4xx) veya onaydan sonraki 1 saat içinde gönderilemedi |
| `uncertain` | Beş deneme hakkı bitti, süre doldu, izin geri çekildi veya son deneme reddedildi, ama bir denemeyi provider kabul etmiş olabilir |
| `skipped` | Kişi onaydan sonra iznini geri çekti |

- **Tekrar deneme:** 5xx, zaman aşımı ve kopan bağlantıda mesaj 5, 20, 80 ve 320 saniye (±%20) aralıklarla en fazla 5 kez denenir. Bağlantı hiç kurulamadıysa 5 saniye (±%20) sonra yeniden denenir, deneme hakkı düşmez; sınır onaydan sonraki 1 saattir. Her denemede aynı `Idempotency-Key` gider, provider mesajı ikinci kez oluşturmaz.
- **429 gelirse:** Provider'ın `Retry-After` ile istediği süre boyunca o kanal bütün worker'larda durur, diğer kanal sürer. Deneme hakkı düşmez. Header yoksa veya geçersizse 5 saniye beklenir.
- **Worker ölürse:** Yarım kalan mesajları en geç yaklaşık 15 saniye sonra başka bir worker alır.
- **Worker durdurulursa:** Yeni mesaj almaz, yoldaki isteklerin sonucunu yazıp kapanır. En kötü durumda 8 saniye sürer.
- **Veritabanı veya provider kapanırsa:** Worker çalışmayı sürdürür, geri gelince devam eder. Aynı hata log'a 30 saniyede en fazla bir satır yazılır.

Bir kampanyanın gönderim durumunu görmek için:

```sh
curl http://localhost:8080/api/campaigns/1/status
```

```json
{"finished": false, "channels": [
  {"channel": "sms", "total": 362, "waiting": 262, "sending": 1, "retrying": 7, "sent": 92,
   "failed": 0, "uncertain": 0, "skipped": 0, "paused_seconds": 3, "next_retry_seconds": 0},
  {"channel": "email", "total": 373, "waiting": 273, "sending": 1, "retrying": 2, "sent": 97,
   "failed": 0, "uncertain": 0, "skipped": 0, "paused_seconds": 1, "next_retry_seconds": 0}]}
```

| Alan | Anlamı |
|---|---|
| `finished` | Gönderilecek mesaj kalmadıysa `true` |
| `channels` | Mesajı olan kanallar. Kapalı kanal ve kimseye ulaşılamayan kanal listede yoktur |
| `waiting` | Henüz hiç alınmamış mesaj |
| `sending` | Bir worker'ın elinde, provider'ın yanıtı bekleniyor |
| `retrying` | En az bir kez alındı ve yeniden denenecek. 429 alanlar da buradadır |
| `sent`, `failed`, `uncertain`, `skipped` | Yukarıdaki tablodaki son durumlar |
| `paused_seconds` | Provider 429 döndüğü için kanalın daha kaç saniye duracağı, durmuyorsa `null`. Duraklama kanalın bütün kampanyalarında görünür |
| `next_retry_seconds` | Sırası en yakın tekrara kalan saniye, tekrar bekleyen yoksa `null` |

Yedi sayının toplamı her zaman `total`'e eşittir. Kampanya yoksa 404 `not_found`, onaylanmadıysa 409 `not_approved` döner. Kampanya sayfası gönderimi bu cevaptan gösterir.

En yeni 20 kampanyayı yeniden eskiye görmek için:

```sh
curl http://localhost:8080/api/campaigns
```

```json
{"campaigns": [
  {"id": 2, "brief": "Bütün kullanıcılara yeni sezon ürünlerimizi duyur.", "created_at": "2026-12-27T18:53:10.123456Z", "status": "sending", "problems": 0},
  {"id": 1, "brief": "Son 60 günde alışveriş yapmayan kullanıcıları %20 indirimle geri çağır.", "created_at": "2026-12-27T18:40:02.654321Z", "status": "finished", "problems": 7}],
 "more": false}
```

`more` `true` ise daha eskisi vardır. Sonraki 20'yi almak için `before`'a gelen son kampanyanın numarası yazılır:

```sh
curl "http://localhost:8080/api/campaigns?before=28"
```

`before` 1 veya daha büyük bir tam sayı değilse 400 `bad_request` döner.

| `status` | Anlamı | Sayfada |
|---|---|---|
| `draft` | Onaylanmadı | Onay bekliyor |
| `queued` | Onaylandı, hiçbir mesajı alınmadı | Sırada |
| `sending` | En az bir mesaj alındı, bitmedi | Gönderiliyor |
| `finished` | Gönderilecek mesaj kalmadı | Gönderildi veya "Bitti, 7 mesaj sorunlu" |

`problems` `failed`, `uncertain` ve `skipped` mesajların toplamıdır.

**Hız:** Mock provider'ın varsayılan oranlarıyla kanal başına saniyede ortalama 55 mesaj ölçüldü. 429 kapatılınca (`PROVIDER_THROTTLE_RATE=0`) 83 oldu. Sebebi, her 429'un bütün kanalı 1-3 saniye durdurması: isteklerin binde 5'i 429 aldığı için kanal zamanın yaklaşık yarısında bekler.

#### Üç worker ile deneme

Bir worker'ı öldürüp birini durdurarak kuyruğun kaldığı yerden sürdüğü görülebilir. Önce üç worker ile başlat:

```sh
docker compose up -d --build --scale worker=3
```

Bir kampanya üret ve onayla ([üretim](#kampanya-metni-üretme), [onay](#onay)). En uzun gönderim için brief olarak "Bütün kullanıcılara yeni sezon ürünlerimizi duyur." kullan. Onaydan hemen sonra, container adları `docker compose ps` çıktısındaki gibi:

```sh
docker kill smart-campaign-composer-worker-1
docker stop smart-campaign-composer-worker-2
```

Mesaj durumları ve provider sayaçları:

```sh
docker compose exec postgres psql -U campaign -c "SELECT channel, status, count(*) FROM messages GROUP BY 1, 2 ORDER BY 1, 2"
docker compose exec provider wget -qO- http://127.0.0.1:8080/stats
```

Bütün mesajlar bitince `accepted`, kanalın `sent` sayısına eşit olmalıdır. Sayaçlar bellektedir; provider yeniden başladıysa veya önceden gönderim yapıldıysa karşılaştırma tutmaz. `duplicates`, provider'ın zaten kabul ettiği mesajın yeniden gelmesidir, ikinci mesaj oluşturmaz.

26 Aralık 2026'da 4.551 mesajla, mock provider'ın varsayılan hata oranlarıyla alınan sonuç (worker-1 gönderimin 6., worker-2 9. saniyesinde kapatıldı):

| | SMS | Email |
|---|---|---|
| `sent` | 2.197 | 2.354 |
| `accepted` | 2.197 | 2.354 |
| `received` | 2.333 | 2.509 |
| `duplicates` | 54 | 59 |
| `max_per_second` | 100 | 100 |

- Öldürülen worker'ın elinde kalan 1 mesaj ikinci almada gitti.
- `docker stop` yoldaki istekleri beklediği için 5,7 saniye sürdü, çıkış kodu 0.
- Mesajların %99'u 55 saniyede gitti. Üst üste hata alan son birkaç mesaj uzun beklemelere kaldı, kuyruk 155 saniyede bitti.
- Worker'lara dokunulmayan üç denemede mesajların %99'u 40-50 saniyede gitti, kuyruk 69, 139 ve 152 saniyede bitti.

### Metrikler

API ve worker sayılarını Prometheus'un metin biçiminde verir. Prometheus kurulu değildir, sayılar komutla okunur.

API:

```sh
curl http://localhost:8080/metrics
```

Worker (adresi yalnızca Docker ağındadır):

```sh
docker compose exec worker wget -qO- http://127.0.0.1:8080/metrics
```

| Metrik | Nerede | Anlamı |
|---|---|---|
| `campaign_messages{channel,status}` | API | Bütün kampanyaların şu anki mesaj sayısı. `status` [Gönderim](#gönderim) tablosundaki `messages.status` değeridir |
| `campaign_channel_paused_seconds{channel}` | API | 429 yüzünden duran kanalın kaç saniye sonra açılacağı, durmuyorsa 0 |
| `campaign_llm_calls_total{step,result}` | API | LLM denemeleri; yeniden deneme ayrıca sayılır, mock da sayılır. `step`: `segment` kitle, `content` metin |
| `campaign_llm_tokens_total{step,direction}` | API | Claude'un bildirdiği tokenlar; `input` girdi, `output` düşünme dahil çıktı |
| `campaign_send_attempts_total{channel,result}` | Worker | Bu worker'ın gönderim denemeleri |

| LLM `result` | Anlamı |
|---|---|
| `ok` | Çıktı kurallara uydu |
| `invalid_output` | Çıktı kurallara uymadı |
| `unsupported` | Brief'te desteklenmeyen bir koşul var |
| `unknown_brief` | Mock LLM brief'i tanımadı |
| `busy` | 429 veya 529 |
| `refused` | Model yazmayı reddetti |
| `permanent` | Key, model adı, bakiye veya harcama sınırı sorunu |
| `timeout` | Süre doldu |
| `canceled` | Sayfa veya sunucu kapandı, deneme yarıda kaldı |
| `other` | Bağlantı koptu, yanıt yarım kaldı veya Claude geçici hata verdi |

| Gönderim `result` | Anlamı |
|---|---|
| `sent` | Provider kabul etti |
| `rejected` | 429 dışındaki 4xx |
| `unknown` | 5xx, zaman aşımı veya kopan bağlantı; provider kabul etmiş olabilir |
| `unreachable` | Bağlantı kurulamadı |
| `throttled` | 429 |
| `unsent` | Süre dolduğu veya worker kapandığı için istek hiç çıkmadı |

- **Sıfırlanma:** `_total` ile biten sayaçlar bellektedir, servis yeniden başlayınca sıfırlanır. Diğer ikisi her istekte veritabanından okunur.
- **Birden fazla worker:** Her worker yalnızca kendi denemelerini sayar. Yukarıdaki komut ilkini okur, ikincisi için `docker compose exec --index 2 worker ...` yazılır.
- **Tokenlar:** Mock LLM ile hep 0'dır. Gerçek sayı faturadan düşük kalabilir: bağlantı yarıda kesilirse Claude son çıktı sayısını gönderemez, yalnızca o ana kadar bildirdiği sayılır.
- **Hata:** API veritabanını 5 saniyede okuyamazsa 503 döner ve hiçbir sayı yazmaz. Worker'ın cevabı veritabanına bağlı değildir.

### Mock provider

`POST /messages/sms` ve `POST /messages/email` isteklerini `Idempotency-Key` ile kabul eder. Kanal başına herhangi bir 1 saniyede 100'den fazla istek gelirse 429 döner. Bunun dışında rastgele hata üretir. Dört oranın toplamı 1'i aşarsa provider başlamaz:

| Davranış | Ortam değişkeni | Varsayılan |
|---|---|---|
| `500` | `PROVIDER_ERROR_RATE` | 0.03 |
| `429` ve 1-2 sn `Retry-After` (sırayla saniye ve HTTP tarihi) | `PROVIDER_THROTTLE_RATE` | 0.005 |
| Mesajı kabul edip bağlantıyı koparma | `PROVIDER_DROP_RATE` | 0.01 |
| Mesajı kabul edip 7 sn sonra yanıtlama | `PROVIDER_SLOW_RATE` | 0.01 |

Sayaçlar, herhangi bir 1 saniyedeki en yüksek istek sayısı dahil:

```sh
docker compose exec provider wget -qO- http://127.0.0.1:8080/stats
```

## Bilinen sınırlamalar

- Mock LLM serbest brief'le çalışmaz, yalnızca beş hazır örneği tanır.
- Mock provider anahtarları ve sayaçları bellekte tutar. Yeniden başlarsa önceki anahtarlar için çift mesaj koruması kaybolur.

Aşağıdakiler onaylanan tasarımın sınırlarıdır.

- **Desteklenmeyen isteği model bildirir.** Model bir koşulu sessizce atlarsa backend bunu fark edemez. Kitleyle ilgisiz saydığı bir isteği bildirirse üretim durmaz, istek `segment` olayında uyarı olarak görünür.
- Kitle koşulları "ve" ile bağlanır; genel "veya" yoktur.
- Bölgeler ("Ege bölgesi") desteklenmez, şehirler tek tek yazılır.
- Süreli harcama ("son 90 günde 1000 TL"), alışveriş sayısı ("en az 3 kez") ve sıralama ("en çok harcayan 100 kişi") desteklenmez.
- Süre yalnızca "son N gün" olabilir. Takvim dönemleri ("geçen ay", "yılbaşından beri") ve "30-60 gün önce" gibi aralıklar desteklenmez.
- Gönderim zamanı seçilemez; "yarın sabah gönder" desteklenmeyen istek sayılır.
- **Brief'teki kanal isteği uygulanmaz.** "Yalnızca SMS at" yazılsa da SMS ve email metni birlikte üretilir.
- Kitle belirtmeyen brief bütün kullanıcıları seçer, sonuçta bu ayrıca belirtilir.
- Az harcayanlarla hiç alışveriş yapmayanlar tek kampanyada birlikte seçilemez.
- **Mesajda yalnızca yüzde oranı, bağlantı, kitlenin harcama sınırı ve gereksiz yere anılan sepet kontrol edilir.** Uydurulmuş başka bir TL tutarı, tarih veya kampanya koşulu yakalanmaz. `https://` olmadan yazılmış, uzantısı yaygın olmayan bir adres de gözden kaçar.
- **Kitle tutarının metne teklif koşulu gibi yazılması her zaman yakalanmaz.** Yazıyla tutar ("dört bin lira") ve tutarsız yazılmış koşul ("yüksek tutarlı alışverişlerinizde") gözden kaçar. Brief kitle tutarını iki veya daha çok kez yazıyorsa bu denetim yapılmaz, çünkü tutar teklifin de koşulu olabilir.
- Teklif kitle tutarını yeniden yazmadan kullanıyorsa ("4.000 TL harcayanlara, aynı tutarın üzerindeki alışverişte %10") doğru metin de uyarı alır.
- **Sepet denetimi cümlenin anlamına bakmaz.** Kitle ve brief sepetten söz etmiyorsa "Ürünleri sepetinize ekleyin" gibi doğru bir cümle de yeniden denenir ve uyarı alabilir. Brief'te "sepet" geçiyorsa denetim yapılmaz.
- **Kitlenin şehri kampanyanın yeri gibi yazılabilir.** Bunu yalnızca prompt önler, kod denetlemez. Şehir seçen kampanyada metni onaylamadan önce okuyun.
- **Rakamsız indirim ifadeleri yakalanmaz.** Mesaj "yarı fiyatına" veya "iki kat indirim" derse bu, brief'teki oranla karşılaştırılmaz.
- "%30 veya 50" ve "%20-30-40" yazımlarında son sayı oran olarak tanınmaz.
- Onaydan sonra alışveriş yapan kişi mesajı yine alır.
- Mesaj onaylanan adrese gider. Kişi onaydan sonra telefonunu veya email'ini değiştirirse mesaj eski adrese gider; numara başkasına geçtiyse mesajı o kişi alır.
- Verisi sık değişen bir sistemde onay sık sık yenilenmek zorunda kalır.
- Provider'a çıkmış istek, izin geri çekilse de durdurulamaz.
- Provider 429'da 1 saatten uzun bir süre isterse kampanyanın o kanaldaki kalan mesajları gitmez; süreleri dolar ve `failed` veya `uncertain` olurlar.
- Email düz metindir, HTML desteklenmez.
- Tek kişiselleştirme değişkeni `{{first_name}}`'dir. Ek alamaz (`{{first_name}}'e`) ve metinde başka süslü parantez kullanılamaz.
- Yedek hitap sabittir ("Değerli Müşterimiz") ve her cümleye uymayabilir. 50 karakterden uzun isimlerin yerine de o yazılır.
- SMS parça sayısı tahmindir; operatör farklı bir kodlama kullanabilir.
- Başka sitelerden gelen istekler engellenir, ama DNS rebinding saldırısı (kötü niyetli bir alan adının bu bilgisayarı göstermesi) engellenmez.
- Email gövdesi en fazla 10.000 karakter olabilir.
- Metin hazırken veritabanı hatası olursa kampanya kaydedilmez ve metin kaybolur, yeniden üretmek gerekir.
- **Uygulama tek şirket içindir ve giriş ekranı yoktur.** Adresi açabilen herkes bütün kampanyaları görür ve onaylayabilir. Bu yüzden `docker-compose.yml` adresi yalnızca bu bilgisayara açar (`127.0.0.1`).
- Silinen kampanya geri getirilemez. Onaylanmış kampanya silinemez.
- Onaylanmış kampanyanın iptali, elle yeniden gönderme ve case'teki bonus özellikler kapsam dışıdır.
- İlk 56 commit GitHub'da `Matt-Soft` hesabıyla görünür, ama hepsini ben yaptım. Commit emailimdeki hesap numarasını bir rakam eksik yazmışım. Geçmişi yeniden yazmamak için düzeltmedim.
