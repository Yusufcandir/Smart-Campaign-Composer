# Smart Campaign Composer

Pazarlamacının doğal dille yazdığı kampanya isteğini hedef kitleye, SMS ve email içeriğine çeviren; onaydan sonra gönderip durumunu izleyen bir uygulama.

**Bugünkü durum:** Servis iskeleti, veritabanı şeması ve sahte kullanıcı verisi hazır. Kampanya akışı ve arayüz henüz yok. Tasarım kararları [DECISIONS.md](DECISIONS.md) dosyasında.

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
| `provider` | Health check, yalnızca Docker ağı içinde |
| `setup` | Şemayı ve seed verisini kurup çıkar; `api` ve `worker` onu bekler |
| `postgres` | PostgreSQL 17, veriler `pgdata` volume'unda |

Go servisleri tek imajı paylaşır.

## Bilinen sınırlamalar

Aşağıdakiler onaylanan tasarımın sınırlarıdır. İlgili özellikler henüz yazılmadı.

- **Desteklenmeyen koşulu model bildirir.** Model bir koşulu sessizce atlarsa backend bunu fark edemez.
- **Mesajda yalnızca yüzde oranı kontrol edilir.** Uydurulmuş bir TL tutarı, tarih veya kampanya koşulu yakalanmaz.
- Onaydan sonra alışveriş yapan kişi mesajı yine alır.
- Verisi sık değişen bir sistemde onay sık sık yenilenmek zorunda kalır.
- Provider'a çıkmış istek, izin geri çekilse de durdurulamaz.
- Email düz metindir.
- Giriş ekranı, kampanya iptali, elle yeniden gönderme ve case'teki bonus özellikler kapsam dışıdır.
