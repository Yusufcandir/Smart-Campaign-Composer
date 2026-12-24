# Smart Campaign Composer

Pazarlamacının doğal dille yazdığı kampanya isteğini hedef kitleye, SMS ve email içeriğine çeviren; onaydan sonra gönderip durumunu izleyen bir uygulama.

**Bugünkü durum:** Servis iskeleti, veritabanı şeması, sahte kullanıcı verisi ve mock provider hazır. Kampanya akışı ve arayüz henüz yok. Tasarım kararları [DECISIONS.md](DECISIONS.md) dosyasında.

## Kurulum

Gereken: Docker ve Docker Compose (5.8.1 ile denendi). `.env` dosyası gerekmez.

```sh
docker compose up --build
```

Kontrol:

```sh
curl http://localhost:8080/healthz
```

Beklenen yanıt `{"status":"ok"}`. 8080 portu doluysa servis başlamaz.

Durdurmak için `docker compose down`, veritabanını da silmek için `docker compose down -v`.

### Seed verisi

İlk açılışta 3.000 sahte kullanıcı ve alışveriş geçmişleri yüklenir. Emailler `@example.com`, telefonlar geçersiz `+90 000` alan kodunu kullanır. Tekrar açmak veriyi çoğaltmaz.

**30 gün sınırı:** Tarihler ilk kurulum anına göre hesaplanır. "Son 30 gün" kullanan kitleler günler geçtikçe küçülür ve kurulumdan 30 gün sonra boşalır. Veriyi yenilemek için veritabanını silip yeniden başlat:

```sh
docker compose down -v
docker compose up --build
```

## Test

```sh
make test
```

Docker ve `make` dışında bir şey gerekmez. Testler container içinde, uygulamadan ayrı ve geçici bir PostgreSQL'e karşı çalışır.

## Mimari

| Servis | Bugün yaptığı |
|---|---|
| `api` | `GET /healthz`; veritabanına ulaşamazsa 503 döner. Dışarıya açık tek servis, yalnızca `127.0.0.1` |
| `worker` | Aynı health check, yalnızca Docker ağı içinde |
| `provider` | Mock SMS/email provider, yalnızca Docker ağı içinde |
| `setup` | Şemayı ve seed verisini kurup çıkar; `api` ve `worker` onu bekler |
| `postgres` | PostgreSQL 17, veriler `pgdata` volume'unda |

Go servisleri tek imajı paylaşır.

### Mock provider

`POST /messages/sms` ve `POST /messages/email` isteklerini `Idempotency-Key` ile kabul eder. Kanal başına herhangi bir 1 saniyede 100'den fazla istek gelirse 429 döner. Bunun dışında rastgele hata üretir:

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

- Mock provider anahtarları ve sayaçları bellekte tutar. Yeniden başlarsa önceki anahtarlar için çift mesaj koruması kaybolur.

Aşağıdakiler onaylanan tasarımın sınırlarıdır. İlgili özellikler henüz uygulamaya bağlı değil.

- **Desteklenmeyen koşulu model bildirir.** Model bir koşulu sessizce atlarsa backend bunu fark edemez.
- Kitle koşulları "ve" ile bağlanır; genel "veya" yoktur.
- Bölgeler ("Ege bölgesi") desteklenmez, şehirler tek tek yazılır.
- Süreli harcama ("son 90 günde 1000 TL") ve alışveriş sayısı ("en az 3 kez") desteklenmez.
- Az harcayanlarla hiç alışveriş yapmayanlar tek kampanyada birlikte seçilemez.
- **Mesajda yalnızca yüzde oranı kontrol edilir.** Uydurulmuş bir TL tutarı, tarih veya kampanya koşulu yakalanmaz.
- Onaydan sonra alışveriş yapan kişi mesajı yine alır.
- Verisi sık değişen bir sistemde onay sık sık yenilenmek zorunda kalır.
- Provider'a çıkmış istek, izin geri çekilse de durdurulamaz.
- Email düz metindir, HTML desteklenmez.
- Tek kişiselleştirme değişkeni `{{first_name}}`'dir. Ek alamaz (`{{first_name}}'e`) ve metinde başka süslü parantez kullanılamaz.
- Yedek hitap sabittir ("Değerli Müşterimiz") ve her cümleye uymayabilir. 50 karakterden uzun isimlerin yerine de o yazılır.
- SMS parça sayısı tahmindir; operatör farklı bir kodlama kullanabilir.
- Giriş ekranı, kampanya iptali, elle yeniden gönderme ve case'teki bonus özellikler kapsam dışıdır.
