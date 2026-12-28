# Kararlar

Her kararda ne seçildiği, nedeni, değerlendirilen alternatifler ve bedeli yazar.

## 1. Backend: Go

**Neden:** Birden fazla worker ve eşzamanlı gönderim goroutine'lerle kolay yönetilir. API, worker ve mock provider aynı koddan küçük Docker imajlarıyla çalışır.

**Alternatif:** PHP. Uzun yaşayan worker ve eşzamanlı HTTP için ek araç gerekir.

## 2. Frontend: Vue

**Neden:** E-posta seçimi serbest bırakıyor, case metni Vue istiyor. Vue ikisini de karşılar.

## 3. Veritabanı ve kuyruk: PostgreSQL

**Neden:** Onay ile mesajların kuyruğa yazılması tek transaction'da olur; biri kaydedilip diğeri kaybolmaz. İki kanalda toplam 200 mesaj/sn bu yapı için düşük bir yük.

**Alternatif:** Redis veya ayrı bir mesaj kuyruğu. İki sistem arasında tutarlılık sorunu ve işletilecek ek bir servis getirir.

**Bedel:** Kuyruk ve uygulama aynı veritabanını paylaşır. Çok daha yüksek hacimde ayrılmaları gerekir.

**Kural:** Provider'a HTTP isteği sürerken veritabanı transaction'ı açık tutulmaz.

## 4. Veri modeli: `messages` hem kayıt hem kuyruk

**Neden:** Durum tek yerde olduğu için çökme senaryolarını anlamak ve test etmek kolay. Case deneme geçmişi istemiyor.

| Alternatif | Neden seçilmedi |
|---|---|
| `messages` + `send_jobs` + `attempts` | Her denemenin kaydı kalır, ama üç tablonun uyumlu tutulması gerekir |
| Alıcıları önizlemede `draft` satır olarak yazmak | Kitlenin onay anında sabitlenmesi kararıyla çelişir, onaylanmayan kampanyalar binlerce satır bırakır |

**Bedel:** Yalnızca deneme sayısı ve son hata saklanır. Tek tek denemeler log'dadır.

### Durumlar

```text
pending ──► sending ──► sent       provider kabul etti
   ▲           ├──────► failed     gitmediği kesin
   └─ tekrar ──┤
               └──────► uncertain  denemeler bitti, gitmiş olabilir
pending ──► skipped                izin yok, gitmediği kesin
pending ──► failed / uncertain     son gönderim süresi doldu
pending ──► uncertain              izin yok, önceki deneme gitmiş olabilir
```

Zaman aşımı, kopan bağlantı, 5xx ve worker çökmesi `maybe_accepted` işaretini koyar. İşaretli mesaj yalnızca `sent` veya `uncertain` olarak bitebilir. 429 kesin ret sayılır.

### Aynı kişiye ikinci mesaj

`UNIQUE (campaign_id, user_id, channel)`. Versiyon kısıta dahil değildir, yoksa iki versiyon aynı kişiye iki mesaj üretebilirdi. `users.phone` ve `users.email` de `UNIQUE`'tir.

### Veritabanının koruduğu kurallar

Kodda bir hata olsa bile veritabanı şunları reddeder:

- `maybe_accepted` işaretli `failed` veya `skipped`, işaretsiz `uncertain`
- `lease_until` olmadan `sending`; boş `next_attempt_at` veya `deadline_at`. Böyle bir mesaj sonsuza kadar takılırdı
- Başka kampanyanın versiyonunu taşıyan mesaj veya onay

Mesaj kimliği UUID'dir. Sıralı sayı olsaydı, veritabanı sıfırlanınca eski bir `Idempotency-Key` yeniden üretilirdi. Provider içerik farklıysa yeni mesajı 422 ile reddeder, aynıysa eski yanıtı döner (karar 5); iki durumda da mesaj gitmezdi.

`created_at` mesajın kuyruğa girdiği, `finished_at` son durumuna ulaştığı andır. Ayrı bir `sent_at` yoktur; `sent` satırda `finished_at` gönderim anıdır.

## 5. Belirsiz gönderim: `Idempotency-Key`

Bağlantı koptuğunda mesajın gidip gitmediği bilinemez. Mesajın kimliği anahtar olarak gönderilir ve worker çökmesi dahil hiçbir denemede değişmez. Metin onayda satıra yazılır, denemeler arasında yeniden üretilmez.

**Neden:** Aynı anahtarla tekrar denemek mesajı ne kaybeder ne de ikinci kez gönderir.

**Alternatif:** Belirsiz mesajı hiç tekrar denememek. Çift gönderimi önler ama mesaj kaybolabilir.

**Bedel:** "Tek mesaj" garantisi provider'ın anahtarı tanımasına bağlıdır. Provider anahtarı en az son gönderim süresi (1 saat) boyunca saklamalıdır.

### Her deneme tek HTTP isteğidir

Go'nun HTTP istemcisi `Idempotency-Key` taşıyan isteği, yeniden kullanılan bağlantı kopunca kendiliğinden tekrar gönderir. Bu istek slot harcamaz ve deneme sayısına girmez. Bunu kapatmak için `GetBody` boşaltılır.

İstekler `http.Client` ile değil, doğrudan `http.Transport` ile gönderilir; o yönlendirmeleri takip etmez.

Bağlantı havuzu iki kanalın toplam 200 isteği kadar boş bağlantı saklar. Ölçümde aynı anda 200 istekten oluşan üç tur toplam 200 bağlantı açtı. Go'nun varsayılanı olan 2 ile neredeyse her istek yeni bağlantı açardı.

### Mock provider

Mock provider anahtar kontrolü ile kabulü tek kilit altında yapar. Aynı anahtarla eşzamanlı gelen iki istekten biri mesajı oluşturur, diğeri aynı yanıtı alır. Anahtar aynı, içerik farklıysa 422 döner. Kayıtlar bellektedir; mock yeniden başlarsa silinir.

## 6. Worker çökmesi ve süreler

| Süre | Değer | Neden |
|---|---|---|
| HTTP toplam süresi | 5 sn, alma sorgusundan önce başlar, monotonik saatle ölçülür | Normal gecikmeye yer bırakır, takılan isteği keser. Alma sırasındaki bekleme de süreye dahildir |
| Lease (`lease_until`) | 15 sn | HTTP süresinin üç katı; çalışan worker'ın işi elinden alınmaz |
| Slot, normal bitiş | Sonuçtan 1 sn sonra boşalır, istek hiç çıkmadıysa da | Bkz. karar 7 |
| Sonucu yazma | 2 sn, HTTP süresinden ve kapanma sinyalinden bağımsız | Süresi biten isteğin veya kapanan worker'ın sonucu kaybolmasın |
| Sonuç, 1 sn bekleme ve slotu boşaltma | Toplam 3 sn, kapanma sinyalinden bağımsız | 5 sn'lik HTTP süresiyle birlikte 8 sn eder, compose'daki 10 saniyelik sınıra sığar |
| Slot, çökme | Lease ile birlikte, alındıktan 15 sn sonra boşalır | Ayrı bir temizlik işi gerekmez |

Slot ve mesaj aynı transaction'da alınır. Sonuç hemen yazılır, slot 1 saniye sonra ayrı bir sorguyla boşaltılır. Worker arada ölürse veya boşaltma yazılamazsa slot lease ile boşalır. Lease süresi dolan `sending` satırını temizlik `maybe_accepted` işaretiyle kuyruğa geri koyar, başka bir worker alır. Beşinci denemesiyse geri koymaz, `uncertain` yapar.

Her almada `claim_no` artar. Sonuç yalnızca `claim_no` hâlâ aynıysa yazılır; donup geç uyanan worker yeni sonucu ezemez.

Slot satırı da sahibini (`message_id`, `claim_no`) tutar ve yalnızca bu ikisi eşleşirse boşaltılır. Böylece 15 saniyeden sonra uyanan worker, artık başka bir denemeye ait olan slotu boşaltamaz.

Lease'i ve son gönderim süresi dolanları ayrı bir temizlik sorgusu kapatır; kanal 429 yüzünden dururken de çalışır. Alma sorgusu temizliği beklemez, süresi dolan mesajı kendisi de seçmez.

Alma ve temizlik satırları `FOR UPDATE SKIP LOCKED` ile kilitler: başka bir worker'ın elindeki satır beklenmez, atlanır.

### Döngü

SMS ve email ayrı döngülerde alınır; bir kanalın yavaş provider'ı diğerini bekletmez. Temizlik üçüncü bir döngüde saniyede bir çalışır.

Her almadan sonra 50 ms beklenir. Kuyruk boş, slotlar dolu veya iş var, süre aynıdır. Ölçüm: boş kuyrukta worker başına saniyede yaklaşık 40 sorgu; üç worker ile 121 sorgu, worker başına %2'den az, PostgreSQL'de yaklaşık %12 CPU.

**Neden 50 ms:** Boşalan slot en çok bu kadar boş bekler; 1 saniyelik slot beklemesinin yanında hıza etkisi küçüktür. **Alternatif** `LISTEN/NOTIFY` ile uyandırmaktı: boşta sorgu atılmazdı, ama açık tutulacak ayrı bir bağlantı gerekirdi ve boşalan slot için yine saat tutmak gerekirdi.

Veritabanı hatasında döngü 1 saniye bekleyip sürer, provider hatasında mesaj kuyruğa döner; ikisi de worker'ı durdurmaz. Aynı hata türü log'a 30 saniyede en fazla bir satır yazılır, satırda aradaki hata sayısı vardır. **Bedel:** Hata bittiğinde ayrı bir "düzeldi" satırı yazılmaz ve son satırdan sonraki hataların sayısı bir sonraki hataya kadar görünmez.

### Kapanma

SIGTERM gelince yeni alma başlamaz. Süren alma sorgusu iptal edilmez: veritabanında tamamlanmış ama yanıtı okunmamış olsaydı, mesajları ve slotları 15 saniyelik lease'i beklerdi. Alınmış ama isteği çıkmamış mesaj deneme hakkı harcamadan kuyruğa döner. Yoldaki istekler ve sonuçların yazılması beklenir, veritabanı havuzu en son kapanır.

| Sinyal ne zaman geldi | En kötü süre |
|---|---|
| Alma sorgusu sürerken | 2 sn alma + 3 sn sonuç, bekleme ve boşaltma = 5 sn |
| İstek yoldayken | 5 sn (alma dahil) + 3 sn = 8 sn |
| Temizlik sürerken | 2 sn, diğerleriyle aynı anda |

En kötü toplam 8 saniyedir. Compose'da `worker` ve `api` için `stop_grace_period: 10s` yazar.

**Neden açıkça yazılıyor:** Docker'ın varsayılanı 10 saniye sanılıyordu. Docker 29.10.2'de ayar yazılmadan 3 saniye ölçüldü: yük altındaki worker altı denemenin altısında yarıda öldürüldü (çıkış kodu 137). `10s` yazınca aynı yükte işini bitirip 0 ile çıktı. **Alternatif** süreleri 3 saniyeye sığdırmaktı; normal gecikmeye yer kalmazdı, daha çok mesaj belirsiz sayılırdı.

`docker stop -t 3` gibi daha kısa bir süre elle verilirse worker yine yarıda ölür. Mesaj kaybolmaz, yarım kalanları lease dolunca başka bir worker alır. Compose'da worker provider'a bağlıdır; `docker compose down` önce worker'ı durdurur, yoldaki isteklerin yanıtı gelebilir.

Worker isteği göndermeden önce 5 saniyelik süresinin dolup dolmadığına bakar, dolduysa göndermez. Bu kontrol ile gönderim arasında donarsa istek yine çıkabilir: anahtar sayesinde ikinci mesaj oluşmaz, ama o istek hız sınırının dışında kalır.

## 7. Hız sınırı: kanal başına 100 slot

`rate_slots` tablosunda kanal başına 100 satır vardır. Her deneme bir slot alır ve slot yanıttan 1 saniye sonra boşalır. Aynı slotun iki isteği provider'a 1 saniyeden yakın varamaz; bu yüzden herhangi bir 1 saniyelik aralıkta en fazla 100 istek varır. Tekrar denemeler de slot harcar.

**Neden:** Sınır yalnızca bizim çıkışımızda değil, provider tarafında ve birden fazla worker ile de korunur.

| Alternatif | Herhangi bir 1 saniyede en fazla |
|---|---|
| Sabit pencere | 200, pencere sınırında |
| Token bucket (100 hız, 100 birikim) | 200 |
| 10 ms sabit aralık | Çıkışta 100, ağ gecikmesiyle varışta aşabilir |

**Bedel:** Hız gecikmeyle düşer. Ortalama 150 ms için hesap 100 / 1,15 ≈ 87 mesaj/sn. Mock'un varsayılan hata oranlarıyla ama 429 kapalıyken üç worker'la ölçülen hız kanal başına yaklaşık 83 mesaj/sn: tekrarlar da slot harcar, zaman aşımına uğrayan istek slotu 6 saniye tutar. 429 açıkken hız karar 8'dedir. Zaman aşımından sonra ağda takılıp çok geç varan veya donan bir worker'dan geç çıkan istek (karar 6) bu garantinin dışındadır.

Mesajlar tek tek değil, boş slot sayısı kadar toplu alınır. **Alternatif** tek tek almaktı: sorgu daha basit olurdu, ama her mesaj ayrı bir sorgu ve transaction isterdi. **Bedel:** Bir worker mesaj alırken kanalın bütün boş slotlarını kısa süre kilitler, o sırada soran diğer worker mesaj alamaz ve yeniden sorar.

### 1 saniye monotonik saatle beklenir

Slotun 1 saniyelik beklemesini veritabanı değil, isteği gönderen worker Go'nun monotonik saatiyle ölçer. Bu sırada slot lease ile dolu kalır. Süre dolunca worker slotu `free_at = '-infinity'` yaparak boşaltır; saat geri atlasa da slot boş görünür.

**Neden:** Duvar saati ileri atlayabilir. Docker Desktop'ta PostgreSQL saatinin yaklaşık 32 saniyede bir 2,4 saniye ileri atladığı, bir kez de 1,07 saniye geri gittiği ölçüldü. İlk yazımda `free_at` "şimdi + 1 saniye" idi: atlama anında dinlenen bütün slotlar birden boşaldı ve 12 worker'la 1 saniyede 200 istek görüldü. Aynı ölçümde yeni kod, saat üç kez atladığı halde hiçbir saniyede 100'ü geçmedi.

**Alternatif:** Duvar saatinde kalıp beklemeyi uzatmak. Atlama ne kadar büyükse o kadar uzatmak gerekirdi, hız düşerdi ve sınır yine garanti olmazdı.

**Bedel:** Her sonuç için ikinci bir sorgu gerekir ve worker'daki iş 1 saniye daha uzun sürer. Havuz buna yetiyor: 4 bağlantı ve kanal başına 87 mesaj/sn ile iki sorgu ve bağlantı beklemesi 1 saniyeye ortanca 37 ms, en çok 101 ms ekledi. Bu yüzden boşaltmalar toplu yazılmaz. 1 saniyelik beklemede ölen worker'ın slotu lease dolana kadar boş yere bekler.

### Kalan sınır: lease duvar saatiyle ölçülür

Lease'i başka worker'lar da görmelidir, bu yüzden veritabanı saatine bağlıdır. Saat bir deneme sürerken aşağıdaki paydan fazla ileri atlarsa, çalışan worker'ın mesajı ve slotu başka bir worker'a geçebilir.

| | En geç ne zaman biter | 15 sn'lik lease'in payı |
|---|---|---|
| Mesaj, sonucu yazılana kadar | 5 sn HTTP + 2 sn yazma = 7 sn | 8 sn |
| Slot, 1 saniyelik bekleme bitene kadar | 5 sn HTTP + 1 sn bekleme = 6 sn | 9 sn |

Ölçülen 2,4 saniyelik atlama bu payların içindedir. Pay aşılırsa mesaj aynı anahtarla yeniden gider, provider ikinci mesaj oluşturmaz; ama o anda saniyede 100 sınırı aşılabilir. Lease'i uzatmak payı büyütür, ölen worker'ın mesajını ve slotunu da o kadar geç kurtarır.

Tekrar beklemesi ve son gönderim süresi de duvar saatiyle ölçülür. Atlama onları birkaç saniye kaydırır, hız sınırını etkilemez.

Yazılan süreler `clock_timestamp()` ile hesaplanır. "Süresi geldi mi" karşılaştırması `now()` ile yapılır, çünkü `clock_timestamp()` indeksle aranamaz.

## 8. Retry ve 429

| Durum | Davranış | Deneme hakkı |
|---|---|---|
| 5xx, zaman aşımı, kopan bağlantı | Artan bekleme ile tekrar | Düşer, en fazla 5 |
| Worker çöktü | Lease dolunca (15 sn) ek bekleme olmadan tekrar | Düşer, en fazla 5 |
| Bağlantı hiç kurulamadı, adres çözülemedi | 5 sn (±%20) sonra tekrar. Mesajın gitmediği kesindir: `maybe_accepted` konmaz | Düşmez |
| İstek hiç çıkmadı (süre alırken doldu veya worker kapanıyor) | Beklemeden kuyruğa döner | Düşmez |
| 429 | `Retry-After` kadar bütün kanal durur. Mesaj ek bekleme olmadan sıraya döner | Düşmez |
| 429 dışındaki 4xx | Tekrar denenmez | - |

### Deneme sınırı ve beklemeler

Hak düşüren 1., 2., 3. ve 4. denemeden sonra 5, 20, 80 ve 320 saniye beklenir. Her beklemeye ±%20 rastgele sapma eklenir, birlikte hata alan mesajlar birlikte dönmesin. Beş deneme böylece 5,7-8,5 dakikaya yayılır.

Hak mesaj alınırken sayılır, düşmemesi gereken sonuçta geri verilir. Beşinci hak da belirsiz biterse mesaj `uncertain` olur. Beşinci denemede kesin ret gelirse `failed`, önceki bir deneme belirsizse `uncertain` olur. Bugün hak düşüren ve tekrar denenen her hata belirsizdir; bu yüzden `failed` yalnızca kesin retten veya son gönderim süresinin dolmasından gelir.

| Beklemeler | Toplam | 1 dk | 5 dk | 30 dk | Kesintisiz kampanyanın son mesajı |
|---|---|---|---|---|---|
| 5/10/20/40 sn | 75 sn | 3 | 4.551 | 4.551 | 68 sn |
| **5/20/80/320 sn** | 7 dk | 3 | 227 | 4.551 | 116 sn |
| 30/120/480/1500 sn | 35 dk | 1 | 10 | 296 | 432 sn |

Tablo, provider onaydan başlayarak o süre boyunca her isteğe 500 dönerse 4.551 mesajdan kaçının `uncertain` kaldığını gösterir. **Sayılar ölçüm değil, simülasyondur**; simülasyonda 429 bütün kanalı durdurur. Kısa beklemeler 5 dakikalık kesintiyi atlatamaz, uzun beklemeler sıradan bir hatayı dakikalarca geciktirir.

**Bedel:** Kesintisiz kampanyada da üst üste hata alan birkaç mesaj yaklaşık 2 dakikaya kalır. 5 dakikadan uzun süren 500'lerde mesajlar `uncertain` olur ve kendiliğinden yeniden gönderilmez.

**Ölçüldü:** 4.551 mesajlık iki denemede provider ilk 1 dakika her isteğe 500 döndü, sonra varsayılan oranlarla açıldı. 5 ve 3 mesaj `uncertain` kaldı (simülasyon 3 diyordu), kalanların hepsi gitti. Kuyruk 548 ve 537 saniyede bitti; ilk dakikada iki-üç hak harcayan mesajlar 80 ve 320 saniyelik beklemeleri doldurdu.

### Bağlantı kurulamayınca neden hak düşmüyor

İstek provider'a ulaşmadığı için aynı mesajı yeniden denemenin riski yoktur; mesajın değil provider'ın sorunudur. Sınır, 1 saatlik son gönderim süresidir.

**Alternatif** hakkı düşürmekti. Provider onaydan başlayarak kapalı kalırsa, 5/20/80/320 beklemeleriyle 4.551 mesajdan gitmeyenler (**simülasyon**):

| Kesinti | Hak düşerse, bağlantı hemen reddediliyor | Hak düşerse, bağlantı 5 sn askıda | Hak düşmezse |
|---|---|---|---|
| 1 dk | 4 `uncertain` | 0 | 0 |
| 5 dk | 227 `uncertain` | 3 `uncertain` | 0 |
| 30 dk | 4.551 `failed` | 4.551 `failed` | 0, açıldıktan yaklaşık 2 dk sonra biter |

Compose ağında **ölçüldü:** provider container'ı kapalıyken adı çözülemez ve bir deneme yaklaşık 3,6 saniye sürer. 4.551 mesaj provider kapalıyken onaylandı ve provider 5 dakika kapalı kaldı. Bu sürede 12.200 deneme yapıldı, hata türü hep `unreachable` idi ve hiçbirinin hakkı düşmedi. Provider açılınca hepsi 71 saniyede gitti, `uncertain` veya `failed` kalan olmadı.

**Bedel:** Kesinti boyunca boşuna bağlantı denenir. Bağlantı hemen reddediliyorsa bu, simülasyona göre 30 dakikada iki kanalda toplam yaklaşık 330 bin denemedir; hızı yine slotlar sınırlar. Adres kalıcı olarak yanlışsa sonuç ancak 1 saat sonra belli olur.

### Worker çökünce neden hak düşüyor

Worker isteği gönderdikten sonra ölmüş olabilir. Hak düşmeseydi worker'ı her seferinde çökerten bir mesaj 1 saat boyunca denenirdi. Ek bekleme yoktur, çünkü mesaj zaten 15 saniyelik lease'i beklemiştir. **Bedel:** İstek hiç çıkmadan ölen worker da hak harcar.

### Yanıtların sonucu

Tek bir HTTP isteğinin sonucu:

| Yanıt | Sonuç | `last_error` |
|---|---|---|
| 2xx | Gitti. Gövde bozuk, yarım, 4 KB'tan büyük veya hiç bitmiyor olsa da; o zaman provider kimliği boş kalır | - |
| 3xx | Belirsiz, tekrar denenir. Yönlendirme takip edilmez | `http_302` |
| 429 | Kesin ret, deneme hakkı düşmez | `http_429` |
| Diğer 4xx (401 ve 408 dahil) | Kesin ret, tekrar denenmez | `http_400` |
| 5xx ve tanınmayan kodlar | Belirsiz, tekrar denenir | `http_500` |
| Bağlantı kurulduktan sonra süre doldu | Belirsiz, tekrar denenir | `timeout` |
| Bağlantı kurulduktan sonra koptu | Belirsiz, tekrar denenir | `connection_lost` |
| Bağlantı kurulamadı, adres çözülemedi veya bağlanırken süre doldu | Kesin gitmedi, tekrar denenir, deneme hakkı düşmez | `unreachable` |
| Adres geçersiz | Kesin gitmedi, tekrar denenir, deneme hakkı düşmez | `invalid_url` |
| Süre istekten önce doldu | İstek çıkmadı, beklemeden kuyruğa döner | `expired` |
| Worker istekten önce kapandı | İstek çıkmadı, beklemeden kuyruğa döner | `shutdown` |

**3xx neden belirsiz:** Provider'ın sözleşmesinde yönlendirme yoktur, bu yüzden mesajı alıp almadığı bilinemez. Alternatif kesin ret saymaktı; geçici bir yanlış yönlendirme bütün kampanyayı `failed` yapardı.

**401 neden kesin ret:** Tekrar etmek yanlış bir API key'i düzeltmez. **Bedel:** Gerçek bir provider'da key yanlışsa veya süresi dolduysa bütün mesajlar ilk denemede `failed` olur ve kampanya kendiliğinden yeniden gönderilmez. Alternatif 401'de kanalı durdurup key'in düzeltilmesini beklemekti; mock provider key istemediği için yazılmadı. 408 de aynı kurala uyar.

`last_error` alanına yalnızca bu türler yazılır. Go'nun hata metninde adres bulunabilir, o metin veritabanına ve log'a girmez.

**Bağlantı kurulamayınca neden belirsiz sayılmıyor:** İstek provider'a hiç ulaşmamıştır, süre dolunca mesaj `failed` olabilir. Alternatif bunu da belirsiz saymaktı; provider kapalıyken bütün mesajlar `uncertain` görünürdü. Mesajın önceki bir denemesi belirsizse işaret kalır.

### 429 bütün kanalı durdurur

**Neden bütün kanal:** Sınırı koyan provider'a başka mesajlarla yüklenmemek için. Alternatif yalnızca o mesajı bekletmekti; daha hızlı ama provider'ı zorlamayı sürdürürdü. Diğer kanal etkilenmez.

**Tek ifade:** Mesajın sonucu ve `channels.paused_until` aynı SQL ifadesinde yazılır; biri yazılıp diğeri kaybolmaz. Yeni süre öncekinden kısaysa `GREATEST` eskisini korur. Mesajı bu arada başka bir deneme aldıysa mesaj değişmez, kanal yine durur.

**Alma:** Duran kanalda alma sorgusu mesaj seçmez ve slot kilitlemez. Sorgu 50 ms'de bir yine çalışır ve `paused_until` değerini de döner; başka bir worker'ın yazdığı duraklama ek sorgu olmadan böyle öğrenilir. Temizlik sürer, süresi dolan ve izni geri çekilen mesajlar kapanır.

**Saat:** `paused_until` duvar saatidir ve atlayabilir (karar 7). Worker yeni bir değer görünce kalan süreyi kendi monotonik saatiyle de sayar. Kanal, ikisi de dolunca açılır.

| Duraklama sırasında veritabanı saati | Sonuç |
|---|---|
| İleri atlar | Monotonik süre dolana kadar açılmaz |
| Geri atlar | En çok atlama kadar geç açılır |

**429 veritabanına yazılamazsa** onu alan worker kendi içinde yine durur. Diğer worker'lar bunu bilmez, sürer ve kendi 429'larını alabilir. Mesaj `sending` kalır, lease dolunca hak düşürerek kuyruğa döner.

**Bedel:**
- 429 yazıldığında yolda olan istekler yine varır. Diğer worker'lar duraklamayı en geç bir sonraki almada, yaklaşık 50 ms sonra görür; o arada aldıkları mesajlar da gider.
- Saat, 429'un yazılması ile bir worker'ın onu görmesi arasında veya worker duraklama sırasında başlamadan önce ileri atlarsa o worker atlama kadar erken açar.
- Hız düşer:

| 4.551 mesaj, üç worker | 429 yok | 429 binde 5 (varsayılan) |
|---|---|---|
| **Ölçüm**, kanal başına | 83-84 mesaj/sn | 47-67 mesaj/sn, ortalama 55 |
| **Ölçüm**, kanalın durduğu süre | - | Zamanın %42-67'si, ortalama %54 |
| **Simülasyon**, kanal başına | 83 mesaj/sn | 53 mesaj/sn, kanal zamanın %63'ünde durur |
| **Simülasyon**, yalnızca mesaj beklese | - | 77 mesaj/sn |

Ölçüm 429 açıkken üç, kapalıyken bir kampanyadandır ve kanalın ilk %85'i gidene kadarki süreyi kapsar. Saniyede 100 istekte binde 5 oranı, kanal çalışırken ortalama iki saniyede bir 429 demektir; her biri kanalı 1-3 saniye durdurur (1 veya 2 saniyelik süre, tarihte 1 saniyelik pay). Mesajların %99'u 40-50 saniyede, sonuncusu 69, 139 ve 152. saniyede gitti: üst üste hata alan birkaç mesaj 80 saniyelik beklemeye kalır.

**Ölçüldü:** Sayaçların 10 ms'de bir okunduğu iki denemedeki 43 duraklamanın hiçbirinde, 429 yazıldıktan 0,3 saniye sonrasından duraklama sonuna kadar provider'ın `received` sayacı artmadı. İlk 0,3 saniyede yolda olan toplam 135 istek vardı, bir duraklamada en çok 47. Provider o sırada yeniden başlatıldıysa bağlantı geç kurulduğu için yoldaki istekler 1,5 saniyeye kadar varmayı sürdürdü; bunlar duraklamadan önce alınmış mesajlardı, duraklama görüldükten sonra yeni mesaj alınmadı.

**Sonsuz bekleme:** Her mesajın onaydan 1 saat sonra dolan bir `deadline_at` değeri vardır. Süre dolunca, kanal dururken bile mesaj `failed` veya `maybe_accepted` ise `uncertain` olur. Geç kalmış bir kampanya mesajını göndermektense durmak tercih edildi. **Bedel:** Provider 1 saatten uzun bir süre isterse, doğru veya yanlış, kampanyanın o kanaldaki kalan mesajları gitmez.

### `Retry-After` nasıl okunur

| `Retry-After` | Bekleme |
|---|---|
| Saniye, yalnızca rakam (baştaki ve sondaki boşluk sayılmaz) | O kadar |
| HTTP tarihi, üç biçimi de | Yanıtın `Date` header'ına göre fark + 1 sn. `Date` yoksa veya bozuksa kendi saatimize göre |
| Yok veya geçersiz (`abc`, `-5`, `+5`, `5s`, `1.5`) | 5 sn, log'a uyarı |
| Geçmiş tarih veya `0` | 1 sn, sıkı döngüyü önlemek için |
| 24 saatten uzun, tamsayıya sığmayan sayı dahil | 24 saat, bozuk bir header kanalı süresiz kilitlemesin |
| Birden fazla kez gelmiş | En uzunu; geçersiz olan 5 sn sayılır ve uyarı yazılır |

**Birden fazla header'da neden en uzunu:** Hangisinin doğru olduğu bilinemez; en uzunu beklemek hiçbirinin istediğinden erken dönmez. Alternatif ilkini almaktı, araya giren bir proxy'nin eklediği kısa süreye uyulabilirdi. **Bedel:** Yanlış olan uzunsa boşuna beklenir, en çok 24 saat.

**Neden 1 sn pay:** HTTP tarihinde saniyenin kesri yoktur. Pay olmasa hesaplanan süre istenenden 1 saniyeye kadar kısa çıkabilirdi.

**Uyarıda ne yazılır:** Yalnızca `missing` veya `invalid`, header'ın değeri yazılmaz. Diğer worker hataları gibi 30 saniyede en fazla bir satırdır.

**Yalnızca 429'da okunur:** 503 de `Retry-After` taşıyabilir, ama orada okunmaz ve artan bekleme kalır. 429 mesajın alınmadığını kesin söyler; 503 belirsizdir, hak düşürür ve 5xx ile aynı yoldan gider. **Bedel:** Provider 503'te daha uzun bir süre isterse ondan önce tekrar denenebilir.

## 9. Onay, görülen versiyona bağlıdır

Metin, segment veya kanal değişince ya da önizleme yenilenince değişmez bir `campaign_versions` satırı oluşur. Satır, gidecek mesajların özetini (SHA-256) tutar; içeriği aşağıda. Onay isteği bu versiyonun kimliğini gönderir.

| Durum | Sonuç |
|---|---|
| Versiyon güncel, özet aynı | Mesajlar yazılır |
| Versiyon eski | 409 |
| Kitle, izin veya adres değişmiş; metinde geçen bir isim değişmiş | 409, yeni kişi sayısı ve yeniden onay |
| Metinde geçmeyen isim veya kapalı kanalın adresi ya da izni değişmiş | Özet aynı kalır, onay sürer |
| Aynı versiyonun onayı tekrar gelmiş | İlk sonuç döner: aynı mesaj sayısı ve `approved_at` |
| Kampanya başka bir versiyonla onaylanmış | 409; ilk sonuç dönseydi pazarlamacı gönderdiği versiyonun onaylandığını sanabilirdi |
| Sınırı aşan metin var veya ulaşılabilen kimse yok | 422 ve engeller; önizlemeyle aynı kod hesaplar |

**Neden:** Tek kural daha anlaşılır. Alternatif, izin kaybı gibi azalmaları kabul edip devam etmekti.

**Bedel:** Verisi sık değişen bir sistemde sık sık yeniden onay ister.

### Özetin içeriği

Özet, versiyonun göndereceği mesajların tamamından hesaplanır. Sıra sabittir: alıcılar kullanıcı kimliğine göre küçükten büyüğe, bir kişide önce SMS sonra email. Her mesaj için şu beş alan sırayla girer:

1. Kullanıcı kimliği (ondalık yazıyla)
2. Kanal (`sms` veya `email`)
3. Telefon veya email adresi
4. Email konusu, isim yerleştirilmiş hâliyle; SMS'te boş
5. Metin, isim yerleştirilmiş hâliyle

Her alandan önce bayt uzunluğu 8 bayt (big-endian) olarak yazılır. Yoksa `ab` + `c` ile `a` + `bc` aynı özeti verirdi. Kapalı kanalın ve izni olmayan kişinin mesajı özete girmez.

**Neden:** Özet yalnızca gidecek olanı anlatır. Müşteriye giden hiçbir şeyi değiştirmeyen bir fark yeniden onay istemez.

**Alternatif:** Alanları ayırıcı bir karakterle birleştirmek. Metin o karakteri içerebilirdi.

**Bedel:** Önizleme her açılışta bütün metinleri yeniden üretir. 3.000 kullanıcıda sorun değildir. İsim yerleştirme veya özet kodu değişirse eski taslaklar "kitle değişti" sayılır.

### Önizlemenin iki kişi sayısı

`version.recipients` kaydedildiği andaki, `preview` içindeki sayılar bugünkü kitledir. Özet farklıysa `preview.current` ve `preview.approvable` `false` olur, `blockers` bunu cümleyle söyler.

**Neden:** Yalnızca eski sayıyı göstermek güncel olmayan bir kitleyi doğruymuş gibi sunardı; yalnızca yenisini göstermek değişikliği saklardı.

### Düzenleme ve yenileme

`POST /api/campaigns/{id}/versions` metni ve açık kanalları alır, her seferinde yeni bir versiyon yazar. Aynı metin ve kanallar gönderilirse yalnızca kitle güncel ana göre yeniden hesaplanır; önizleme böyle yenilenir. Brief, segment kuralı ve segment uyarıları önceki versiyondan kopyalanır, istekte gelirse 400 döner. Brief veya kitle değişecekse yeni kampanya üretilir.

- **Eşzamanlı düzenleme:** İstek, üzerinde çalıştığı versiyonu `base_version_id` ile bildirir. Kampanya satırı kilitlenir, son versiyon ondan sonra ayrı bir sorguyla okunur. Tek sorguda okunsaydı kilit beklenirken eklenen versiyon görülmezdi. Son versiyon değilse 409 `stale_version` döner.
- **Onaylanmış kampanya** düzenlenemez, 409 `already_approved` döner.
- **Kapatılan kanal** istekte `null` yazılır, metni saklanır. Yazılmayan alan 400 döner; unutulan bir alan kanalı sessizce kapatmamalıdır. Yeniden açılan kanalın metni istekte gelir ve denetlenir.
- **Geçersiz metin** (boş, bilinmeyen değişken gibi) kaydedilmez; 422 cevabında her alanın sorunu ayrı yazar. **Sınırı aşan metin** kaydedilir ama onayı engeller. Kaç kişide aştığı kitleye bağlıdır ve pazarlamacı bunu önizlemede görür.
- **Brief'te olmayan oran veya bağlantı** yalnızca uyarıdır. Modelin çıktısında aynı durum hatadır: model uydurmuş olabilir, pazarlamacı ise bilerek yazmıştır. **Kitle tutarı** ve **gereksiz sepet** de yalnızca uyarıdır ([Kitle tutarı](#kitle-tutarı), [Gereksiz sepet](#gereksiz-sepet)).
- Sayı, özet ve cevaptaki önizleme aynı alıcı listesinden hesaplanır.

**Alternatif:** Ayrı bir yenileme endpoint'i. Aynı kilit ve kayıt kodunu ikinci kez isterdi.

**Bedel:** Her yenileme bir satır ekler. İki kişi aynı anda düzenlerse geç kalanın değişikliği birleştirilmez, yeniden yapması gerekir.

### Aynı veri görüntüsü ve eşzamanlı onaylar

Tek READ COMMITTED transaction:

1. Kampanya satırı `FOR UPDATE` ile kilitlenir. Aynı versiyon onaylanmışsa ilk sonuç, başka bir versiyon onaylanmışsa 409 döner.
2. Son versiyon ayrı bir sorguyla okunur, istekteki versiyon değilse 409.
3. Kitle, izinler ve isimler **tek SELECT** ile belleğe okunur.
4. Metinler bu listeden üretilir, özet ve engeller bu listeden hesaplanır. Özet farklıysa 409, engel varsa 422.
5. Kampanya onaylanır, mesajlar **aynı listeden** `COPY` ile yazılır. Hata olursa ikisi de geri alınır.

Özet ve yazma ikinci bir sorguya dayanmadığı için farklı veri göremez. İkinci onay 1. adımda bekler, kilidi alınca onaylanmış kampanyayı görür. Mesaj sayısı da kilitten sonra ayrı sorguyla okunur; kilitle aynı sorguda okunsaydı bekleyen onay 0 mesaj sayardı. Yeni versiyon oluşturmak da aynı kilidi alır. `UNIQUE` kısıtı son güvencedir.

**Alternatif:** REPEATABLE READ. Aynı görüntüyü sağlar, ama bekleyen ikinci onay serialization hatası (40001) alır ve transaction'ı baştan deneyen ek kod gerekir.

**Bedel:** Bütün mesajlar tek istekte yazılır. Kendi bilgisayarımda, Docker içinde ölçülen onay süreleri:

| Kitle | Mesaj | Ortanca | En uzun |
|---|---|---|---|
| Seed izinleriyle 2.811 kişi | 4.550 | 461 ms (8 onay) | 499 ms |
| Herkes izinliyken 2.992 kişi | 5.808 | 581 ms (8 onay) | 588 ms |
| Aynı kitle, 10.000 karakterlik email | 5.808 | 1.145 ms (3 onay) | 1.152 ms |

3.000 kullanıcının 8'inin telefonu da email'i de yoktur. Tekrar gelen onay 5 ms sürer. Kitle yüz binlere çıkarsa mesajları arka planda yazmak gerekir.

### Silme

`DELETE /api/campaigns/{id}?version_id=5` onaylanmamış kampanyayı ve bütün versiyonlarını tek transaction'da siler, 204 döner. İstek onaydaki gibi görülen versiyonu taşır; son versiyon değilse 409 `stale_version` döner ve hiçbir şey silinmez. **Neden:** Kampanya başka sekmede düzenlendiyse silen kişi görmediği metni de silerdi. Onaylanmış kampanya silinmez, 409 döner: gönderim kaydı ve aynı kişiye ikinci mesajı önleyen `messages` satırları ona bağlıdır.

Silme de kampanya satırını kilitler, onay ve versiyon denetimi kilitten sonra yapılır. Önce gelen kazanır:

| Önce | Sonra gelen |
|---|---|
| Silme | Onay veya düzenleme 404 alır, mesaj veya versiyon yazılmaz |
| Onay | Silme 409 `already_approved` alır; versiyonu eski olsa da bu söylenir |
| Düzenleme | Silme 409 `stale_version` alır, iki versiyon da kalır |

`GET` kilit almaz; iki sorgusunun arasında silinen kampanya için 500 değil 404 döner. Kodda hata olsa bile veritabanı, mesajı olan versiyonun ve versiyonu kalan kampanyanın silinmesini reddeder. Şema bu yüzden değişmedi, `ON DELETE CASCADE` yoktur.

**Alternatif:** Satırı silmeyip silindi diye işaretlemek. Geri alınabilirdi, ama kampanya okuyan her sorgu işarete bakmak zorunda kalırdı ve kimsenin istemediği taslaklar birikirdi.

Versiyon gövdede değil adrestedir, çünkü `DELETE` isteğinin gövdesini bazı araçlar iletmez.

**Bedel:** Geri alınamaz. Kampanya başka yerde yalnızca yenilendiyse de silmek için son versiyonu görüp yeniden basmak gerekir.

### Onaydan sonra önizleme

Onaylanan kampanyada `preview` `null` olur, yerine `approved` gelir.

**Neden:** Önizleme bugünkü kitleyi anlatır, gidecek mesajlar ise onayda sabitlenmiştir. İkisi birlikte gösterilseydi izin değiştiğinde onaylı kampanyada "onaylanamaz" yazardı.

**Bedel:** Örnek metinler onaydan sonra cevapta yoktur.

Kitle cümlesi `preview` içinde değil `version.audience` alanındadır, onaydan sonra da gelir. Cümle yalnızca kuraldan üretilir ve kural değişmez; bugünkü kitleye bağlı değildir.

### "Son N gün" penceresi

Pencerenin başlangıcı önizleme anına (`as_of`) göre sabittir, üst sınırı yoktur. Yalnızca zaman geçtiği için kitle değişmez, ama önizlemeden sonraki alışverişler dikkate alınır.

**Bedel:** Önizlemeden günler sonra onaylanan kampanyada pencere 30 günden uzundur.

## 10. İzinler ve kitle

- Kitle onay anında sabitlenir. İzin her denemeden hemen önce, mesajın alındığı transaction'da yeniden kontrol edilir.
- İzni geri çekilen mesajı alma sorgusu atlar, temizlik kapatır. Slot harcamaz ve çoğu kişinin izni geri çekilse bile arkasındaki mesajları bekletmez.
- Mesaj onaylanan adrese gider, kişinin telefonu veya email'i sonradan değişse de. Alternatif adresi değişene göndermemekti; numara başkasına geçtiyse daha güvenli olurdu, ama onaylanan kitle sonradan küçülürdü.
- Önceki denemesi belirsiz olan mesaj, izin geri çekildiyse tekrar denenmez ve `uncertain` olur. İlk deneme ulaşmadıysa tekrar denemek izinsiz gönderim olurdu.
- Kanal izni LLM kuralının parçası değildir, her zaman backend uygular.

**Bedel:** Provider'a çıkmış istek geri alınamaz. Onaydan sonra alışveriş yapan kişi mesajı yine alır; bu bilinçli bir karardır.

## 11. Segment kuralı

- Claude yalnızca izinli alanlardan JSON üretir: şehir listesi (dahil veya hariç), son N günde ya da bugüne kadar sepete ekleme ve alışveriş, toplam harcama. Koşullar "ve" ile bağlanır.
- Backend alanları, tipleri ve sınırları doğrular. Eksik alan da hatadır: model `days` alanını unutursa "son 30 gün" sessizce "hiç" anlamına gelmemelidir.
- Desteklenmeyen istek sessizce atlanmaz, onayı engeller. Yoksa mesaj yanlış kitleye veya yanlış zamanda giderdi. Her istek türüyle bildirilir: `audience` (kitle) ve `send_time` (gönderim zamanı) üretimi durdurur, `content` (metnin kendisi) yalnızca uyarı gösterir (karar 14).
- Hata varsa kural hiç dönmez. Boş bir kural "bütün kullanıcılar" demek olduğundan, hatayı kontrol etmeyi unutan kod mesajı herkese gönderebilirdi. Desteklenmeyen koşul ayrı bir hata tipidir. Sorgu da içi boş koşulu "koşul yok" saymak yerine reddeder.
- "Son 30 günde sepete ekleyip alışveriş yapmayan" ifadesinde 30 gün iki koşulu da kapsar. Arayüz bu yorumu açıkça gösterir.
- Okunur cümle LLM'e yazdırılmaz, doğrulanmış kuraldan üretilir. Böylece çalışan sorguyla aynı şeyi söyler.

**Alternatif:** Genel "veya" ve iç içe koşullar. Doğrulaması ve pazarlamacıya anlatılması zor; pratik ihtiyacı şehir listesi karşılıyor.

### Tek sabit sorgu

SQL metni hiç değişmez. Değerler parametre olarak gider, kullanılmayan koşulun parametresi `NULL` olur. LLM çıktısı SQL metnine giremez.

**Alternatif:** Sorguyu kullanılan koşullara göre sabit parçalardan kurmak. Her birleşim için daha iyi plan üretebilir, ama incelenecek tek bir sorgu yerine birçok birleşim olurdu.

**Bedel:** Sorgu her koşul birleşimi için en hızlı plan olmayabilir. 3.000 kullanıcıda sorun değildir.

### Şehirler

Yazım farkları ve yaygın kısa adlar (Afyon, Antep, Maraş, Urfa) 81 illik listeyle düzeltilir (`istanbul` → `İstanbul`). Listede olmayan şehir desteklenmeyen koşul sayılır ve modele yeniden sorulmaz. Sorulsaydı model `Kadıköy`'ü `İstanbul` yapıp kitleyi sessizce büyütebilirdi.

"İstanbul hariç" için model yalnızca hariç tutulan şehri verir, gerisini kod yapar. Model 80 ili tek tek yazsaydı birini unutabilirdi.

"Ege bölgesi" gibi bölgeler desteklenmez. Bölgeyi illere model çevirseydi eksik veya fazla bir il fark edilmeyebilirdi. Mesaj, şehirlerin tek tek yazılabileceğini söyler.

### Toplam harcama en az bir alışveriş ister

Seed'de "en fazla 500 TL", en az bir alışverişi olan 124 kişiyi seçiyor. Hiç alışveriş yapmayan 1.372 kişi de girseydi kitle 1.496 olurdu.

**Neden:** Yanlış kişiye giden mesaj geri alınamaz. Cümle "en az bir alışverişi olup" diye açıkça yazar.

**Bedel:** Az harcayanlarla hiç alışveriş yapmayanlar tek kampanyada birlikte seçilemez.

## 12. İçerik ve SMS sınırı

İki ayrı hesap vardır:

| Hesap | Nasıl sayılır | Sonuç |
|---|---|---|
| Karakter sınırı | UTF-16 birimi. `€` 1, çoğu emoji 2 | SMS 160'ı, email konusu 80'i, email gövdesi 10.000'i aşarsa onay engellenir |
| SMS parça sayısı, GSM | Uzantı karakterleri (`€ [ ] { } \ ~ ^ \|`) 2, diğerleri 1 yer | Tek parça 160, çok parçada parça başına 153 yer |
| SMS parça sayısı, UCS-2 | UTF-16 birimi | Tek parça 70, çok parçada parça başına 67 birim |

- İkisi de isim yerleştirildikten sonra hesaplanır. Parça sayısı onayı engellemez, yalnızca gösterilir. Örneğin içinde bir `€` olan 160 karakterlik GSM metni sınıra uyar ama 161 yer kapladığı için 2 parçadır.
- ş, ğ, ı, İ, Ş, Ğ ve küçük ç GSM alfabesinde yoktur; `₺`, `’` ve `…` da yoktur. Biri bile geçse mesaj UCS-2 olur. İsimdeki tek harf de yeter, bu yüzden parça sayısı kişi başına hesaplanır.
- 2 yer kaplayan bir karakter iki parçaya bölünmez, sonraki parçaya geçer.
- Metin gerçek kitlenin tamamıyla denenir. Sınırı aşan alıcı varsa onay engellenir, sayısı ve en uzun örnek gösterilir. Kontrol edilen metin gönderilen metindir.
- SMS, email konusu ve email gövdesi boş olamaz. Email konusunda satır sonu ve kontrol karakteri olamaz. SMS ve email gövdesinde kontrol karakterlerinden yalnızca satır sonu ve sekme olabilir; PostgreSQL NUL içeren metni kaydetmez, hata kayıt sırasında değil doğrulamada çıkmalıdır.
- Email gövdesi düz metindir, HTML desteklenmez.

- Açık bir kanalda ulaşılabilen kimse yoksa yalnızca uyarı gösterilir, diğer kanal gönderilebilir. Açık kanalların toplamında kimse yoksa onay engellenir.

**Email gövdesinde neden 10.000:** Her alıcının metni ayrı bir mesaj satırı olur. 64 KB'lık bir metin 3.000 kişide yaklaşık 190 MB yazardı. Bedeli, daha uzun bir bültenin gönderilememesidir.

**Alternatifler:** 70 karakterlik tek parça zorunluluğu Türkçe metni çok kısaltır. Alıcıyı atlamak veya metni kesmek pazarlamacının onayladığından farklı bir sonuç doğurur.

### Yedek hitap: "Değerli Müşterimiz"

İsim boşsa değişkenin yerine yazılır ve sınır kontrolüne girer.

**Neden:** Değişkeni silmek "Merhaba ," bırakırdı; noktalamayı kodla düzeltmek hataya açıktır.

**Bedel:** Her cümleye uymaz: "Sayın {{first_name}} Hanım", "Sayın Değerli Müşterimiz Hanım" olur. Kod bunu düzeltmez; yedek hitap gören kişi sayısını ve örnek metni hesaplar ki onaydan önce gösterilebilsin.

### 50 karakterden uzun isim

Yedek hitapla değiştirilir. Daha kısa isimler olduğu gibi yazılır, hiçbir isim kesilmez.

**Neden:** Veritabanında isim uzunluğu sınırsızdır. 200 karakterlik tek bir bozuk kayıt, metin ne kadar kısalırsa kısalsın bütün kampanyanın onayını engellerdi.

**Bedel:** Gerçekten bu kadar uzun ismi olan kişi mesajda adını görmez.

### Değişkenler

Tek geçerli değişken `{{first_name}}`, yazımı da tam böyledir. Bilinmeyen alan, başka bir süslü parantez ve değişkene bitişik ek hatadır.

**Neden:** `{first_name}` gibi bozuk bir değişken müşteriye ham hâliyle giderdi. Doğru ek ise isme göre değişir ("Ali'ye", "Can'a"), sabit bir ek çoğu isimde yanlış olur.

**Bedel:** Metinde süslü parantez kullanılamaz. Değişkenden hemen sonra kesme işareti (yerine kullanılan ``‘ ’ ` ´`` dahil), harf veya rakam gelemez; `'{{first_name}}'` gibi tırnak içine almak da buna takılır.

## 13. Eval ve gerçek Claude API

- `make test` mock LLM ile çalışır ve key gerektirmez. Mock, Claude'un doğruluğunu ölçmez; yalnızca kendi kodumuzu test eder.
- Doğruluk ayrı bir `make eval` komutuyla, gerçek API'ye karşı ölçülür. Az sayıda brief'le denenebilir, token ve tahmini maliyeti yazar, sonucu dosyaya kaydeder.
- Eval kuralın metnini değil, sabit seed ve sabit `as_of` ile **seçtiği kullanıcı kümesini** beklenenle karşılaştırır; eksik ve fazla kişi sayısını yazar. Aynı kitleyi veren farklı yazılmış iki kural eşit sayılır.
- Varsayılan model `claude-haiku-5-5`. Bütçe 2 dolar olduğu için küçük model seçildi.
- **Haiku'da kalındı:** Sonnet 5.6'nın token fiyatı ([2 / 10 $](https://platform.claude.com/docs/en/models/sonnet-5-6/overview)) Haiku 5.5'in ([0,10 / 0,50 $](https://platform.claude.com/docs/en/models/haiku-5-5/overview)) 20 katıdır. Sonnet denenmedi, iki modelin kalite karşılaştırması yoktur.

### Eval nasıl ölçer

- **Uygulamanın kendi üretim kodu çalışır.** Eval prompt'u, doğrulamayı ve yeniden denemeyi kopyalamaz; yalnızca kitle sorgusuna sabit `as_of` verir ve kampanyayı kaydetmez. Kopya olsaydı uygulama değişince eval eskisini ölçerdi.
- **Beklenen kurallar elle yazılır.** Claude'un cevabından üretilseydi hatası doğru sayılırdı. Bir test beklenen her koşulun kitleyi değiştirdiğini denetler; değiştirmeyen koşulu Claude atlasa da sonuç doğru görünürdü. Brief'ler prompt'taki örneklerin aynısı değildir, yoksa ezber ölçülürdü.
- **Key yoksa durur, mock'a geçmez.** Mock'un sonucu gerçek doğruluk sanılabilirdi.
- **Maliyet sınırı önceden bakar.** Sıradaki denemenin en pahalı hâli kalan bütçeye sığmıyorsa başlamaz. Token sayısı gelmeyen (yarıda kopan) çağrı da en pahalı hâliyle sayılır. Fiyatı koda yazılmamış modelde eval başlamaz, çünkü sınır uygulanamaz.
- **Tekrarda önce her brief bir kez denenir.** Sınıra erken gelinirse listenin sonu hiç denenmemiş kalmaz.
- **Rapor prompt ve şemanın özetini (hash) yazar.** İki rapor karşılaştırılırken aynı prompt'un ölçülüp ölçülmediği anlaşılır.

**Bedel:** Fiyatlar koda yazılıdır, liste fiyatı değişirse elle güncellenir. Denemeler sırayla yapılır, çok tekrarlı ölçüm uzun sürer. Hitap ve üslup sayılmaz, raporda insan okur; tek istisna sepet, "kaçırma" ve "bekliyor" sayılarıdır ([Hitap ve kitle bilgisi](#hitap-ve-kitle-bilgisi)). Sınır bir çağrının girdisini en çok 15.000 token kabul eder.

### Key ve model seçimi

`ANTHROPIC_API_KEY` doluysa Claude, boşsa mock kullanılır. Seçim açılışta bir kez yapılır. Key yanlışsa hata gösterilir, mock'a geçilmez; pazarlamacı hazır metni gerçek sonuç sanabilirdi. Key açılışta denenmez, internet olmadan da uygulama açılır.

Model `LLM_MODEL` ile değişir. `ANTHROPIC_MODEL` adını Claude Code da kullanır; bilgisayarında tanımlı olan biri uygulamayı fark etmeden başka bir modelle çalıştırırdı. Aynı nedenle SDK'nın ortam değişkenlerini kendi okuması kapalıdır.

**Bedel:** `ANTHROPIC_API_KEY` adını case istediği için aynı koruma ona uygulanamaz. Terminalde tanımlı bir key `.env`'den önce gelir ve ücretli çağrı başlatır. README bunu söyler, açılış logu seçilen modeli yazar.

### Testler

Claude istemcisi, gerçek SDK sahte bir HTTP sunucusuna bağlanarak test edilir. Şemayla `segment.Parse` ve içerik doğrulaması ayrışamaz: test, giden istekteki şemadan örnekler üretir ve alan, tip veya `null` izni farklıysa kalır.

**Bedel:** Şemayı gerçek API'nin kabul ettiğini ve prompt'ların doğruluğunu bu testler göstermez.

## 14. LLM entegrasyonu

### Stream ve yapılandırılmış JSON

İki ayrı çağrı yapılır:

1. **Segment:** Parçaları ekrana gönderilmez, yanıtın tamamı beklenir. JSON doğrulanır; toplam kişi, SMS alacak ve email alacak kişi sayısı gösterilir. Kural geçersizse, desteklenmeyen istek varsa veya kitle 0 kişiyse ikinci çağrı yapılmaz ve nedeni gösterilir.
2. **İçerik:** SMS metni, email konusu ve email gövdesi tek bir JSON olarak stream edilir. Modele brief'le birlikte seçilen kitlenin okunur cümlesi de gider ([Kitle tutarı](#kitle-tutarı)). Backend gelen parçalardan alan metinlerini ayıklayıp ekrana aktarır.

Ekranda akan metin yalnızca taslaktır. Stream bitince JSON'un tamamı ayrıştırılıp doğrulanır ve ekrandaki metnin yerine geçer. Yalnızca bu son hali kaydedilir ve onaylanabilir.

| Alternatif | Neden seçilmedi |
|---|---|
| Segment ve içerik tek çağrıda | Segment reddedilse bile içerik için token harcanır |
| Düz metin stream, sonra ayrı bir JSON çağrısı | İkinci çağrı ekranda görülenden farklı metin üretebilir |
| JSON'u bekleyip metni sonra akıyormuş gibi göstermek | Gerçek stream değildir |

### Arayüz ve olaylar

`llm.Client` iki metottan oluşur: `Segment` ve `Content`. Her metot tek deneme yapar ve ham JSON döner. Doğrulama, yeniden deneme ve metin ayıklama arayüzün dışındadır; mock ile gerçek Claude aynı koddan geçer.

Tarayıcı `POST /api/generate` ile tek istek atar, yanıt SSE biçiminde akar. Sayfa kapanırsa hangi çağrı sürüyorsa o iptal olur.

**Alternatif:** Tarayıcının `EventSource` aracı. Yalnızca GET yapar ve bağlantı kopunca kendiliğinden yeniden bağlanır; üretim habersiz tekrar başlar, token harcardı.

Brief 1-2.000 karakter olmalıdır, değilse stream başlamadan 400 döner. 2.000 karakter bir kampanya isteği için fazlasıyla yeter; sınır, tek istekte harcanabilecek token'ı ve prompt injection için kullanılabilecek alanı kısıtlar. Veritabanındaki sınırla aynıdır, üretilen kampanya kaydedilirken reddedilmez.

### Claude isteği

| Ayar | Değer | Neden |
|---|---|---|
| Düşünme | Varsayılan (açık) | Koşulları ayırmak çok adımlı bir iş; [kapatmak böyle işlerde kaliteyi düşürür](https://platform.claude.com/docs/en/build-with-claude/thinking/turn-off) |
| `effort` | Segment `high`, içerik `medium` | `medium` [önerilen başlangıç](https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-haiku-5-5#use-effort-to-control-thinking); segmentte neden yükseldiği aşağıda |
| `max_tokens` | İki çağrıda da 8.192 | Düşünme bu sınıra dahildir. Sınır, tek çağrının en yüksek maliyetini de belirler |

Prompt'lar ve şemalar `internal/llm/prompts` altındadır. Şemada iki tercih vardır:

- **81 il şemaya yazılmaz.** Model listeden seçmek zorunda kalsaydı `Kadıköy`'ü `İstanbul` yapabilirdi.
- **Alan sırası korunur.** Model alanları şemadaki sırayla yazar; `unsupported` kuraldan, SMS email'den önce gelir.

**Alternatif:** API'yi SDK olmadan çağırmak. Dolaylı bağımlılıkları azaltırdı, ama stream ayrıştırma ve hata tipleri elle yazılırdı.

### Segment çağrısında `effort` neden `high`

İki çağrı da `medium` ile başladı. 25 Aralık 2026'daki ikinci gerçek denemede case'in örnek brief'i 10 denemenin 5'inde "Bu istekler desteklenmiyor: gönder" hatasıyla engellendi. Model, zaman ifadesi olmayan "gönder" fiilini desteklenmeyen istek saymıştı.

Hatalı 5 çağrının hepsinde düşünme token'ı 0, doğru 5 çağrıda 139-339 idi. Örnek küçüktür ve neden kesin değildir: aynı denemede başka brief'lerde düşünmeden doğru sonuçlanan 4 çağrı da vardı.

İki şey değişti:

- **Prompt:** `send_time` yalnızca gün, saat, tarih veya sıklık gibi bir zaman ifadesi varsa yazılır. "Gönder", "duyur" gibi fiiller tek başına istek sayılmaz.
- **`effort`:** [Dokümana göre](https://platform.claude.com/docs/en/build-with-claude/thinking/adaptive) `medium` düşünmeyi atlayabilir, `high` daha sık düşünür ama garanti etmez. İçerik çağrısında böyle bir hata görülmediği için o `medium` kaldı.

**Alternatif:** "gönder" kelimesini backend'de metin eşleştirerek ayıklamak. Türkçe zaman ifadelerini böyle ayırmak güvenilir olmaz, gerçek bir gönderim zamanı da atılabilirdi.

**Bedel:**

- Segment çağrısı daha çok token harcar ve pazarlamacı kitleyi biraz daha geç görür (aşağıdaki tablo).
- Düşünme token sınırına dahil olduğu için sınır 4.096'dan 8.192'ye çıktı. Tek çağrının en yüksek çıktı maliyeti de iki katına, yaklaşık 0,004 dolara çıktı.
- Segmentin süre sınırı 30 saniyede kaldı. Denemedeki hızla (saniyede yaklaşık 200 token) 8.192 token bu süreye sığmaz; çok uzun düşünen bir çağrı token sınırından önce süreye takılır ve bir kez daha denenir. Görülen en uzun segment çağrısı 825 token ve 3,5 saniyeydi.

**Ölçüm:** İki denemenin loglarındaki bütün segment çağrıları. Brief'ler tam aynı değildir ve prompt da değişti, bu yüzden fark yalnızca `effort`'tan gelmez.

| | Deneme 2, `medium` | Deneme 3, `high` |
|---|---|---|
| Çağrı | 28 | 42 |
| Düşünmeden yanıt | 9 | 0 |
| Çıktı token'ı, ortanca / en çok | 204 / 469 | 411 / 825 |
| Süre, ortanca / en uzun | 1,6 sn / 2,9 sn | 2,1 sn / 3,5 sn |
| Çağrı başına ortalama maliyet | 0,0004 $ | 0,0005 $ |

**Sonuç:** Üçüncü denemede case'in brief'i 20/20 çalıştı. Bu, hatanın bittiğini kanıtlamaz; iki değişiklikten hangisinin ne kadar etkili olduğu da o denemelerden anlaşılmaz. Çıktılar [docs/gercek-claude-denemeleri](docs/gercek-claude-denemeleri) klasöründe.

**Eval karşılaştırması:** 27 Aralık 2026'da `make eval` aynı prompt'u iki effort ile ölçtü: 31 brief, her biri 5 kez. Metin çağrısı ikisinde de `medium` idi.

| | Kitle [`high`](docs/gercek-claude-denemeleri/20261227-201401-claude-haiku-5-5-high-medium.md) | Kitle [`medium`](docs/gercek-claude-denemeleri/20261227-202955-claude-haiku-5-5-medium-medium.md) |
|---|---|---|
| Doğru sonuç | 155/155 | 152/155 |
| Gereksiz uyarı | 10/100 | 26/97 |
| Kitle çağrısı başına çıktı token'ı, ortalama | 412 | 276 |
| Toplam maliyet, metin çağrıları dahil | 0,1508 $ | 0,1360 $ |

`medium`'daki üç hata da case'in brief'indedir: "gönder" yine `send_time` sayıldı ve üretim durdu. Kitle çağrısı bu yüzden `high` kaldı. Beş tekrar küçük bir örnektir; 155/155 hatanın hiç çıkmayacağını göstermez.

### Kitle dışındaki istekler

| Brief | Davranış | Neden |
|---|---|---|
| "Yarın sabah gönder" | Desteklenmeyen istek | Zamanlama yok; atlansaydı mesaj onaydan hemen sonra giderdi |
| "Cuma başlayan indirimi duyur" | Desteklenir | Kampanyanın tarihidir, gönderim zamanı değildir |
| "Yalnızca SMS at" | İki metin de üretilir | Üretim kanala göre değişmez |
| "2000 TL üzeri" | 2000 dahil | Okunur cümle "en az 2.000 TL" yazar |
| "500 TL ve üzeri siparişlerde ücretsiz kargo" | Kitle koşulu sayılmaz | Teklifin kendi geçerlilik koşuludur, metne yazılır |
| "Çankaya'da açılan mağazamızı tanıt" | Kitle koşulu sayılmaz, desteklenmeyen istek de değildir | Mağazanın yeridir. "Keçiören'deki müşterilere" ise kitledir ve üretimi durdurur |
| "Geçen ay", "yılbaşından beri", "30-60 gün önce" | Desteklenmeyen istek | Son N gün değildir; güne çevirmek başka kişileri seçerdi |
| Kitle yazmıyor | Bütün kullanıcılar, uyarıyla | Pazarlamacı uyarıyı onaydan önce görür |

**Bedel:** Bu ayrımları model yapar, backend denetleyemez.

**Duyurulan şeyin yeri (28 Aralık 2026):** Uygulamada denenen bir brief, sepetine ürün ekleyenlere bir ilçedeki yeni mağazanın açılışını duyurmak istiyordu. Model ilçeyi kitle koşulu sanıp `audience` türüyle bildirdi ve üretim boşuna durdu. Prompt ilçeyi desteklenmeyen kitle isteği sayıyor, yerin neyi anlattığını sormuyordu. Artık mağaza, etkinlik veya teklifin yeri ne `cities`'e ne `unsupported`'a yazılır; müşteriyi anlatan yer için kurallar değişmedi.

- **"Emin değilsen `audience`" kuralı kaldı.** Boşuna duran brief düzeltilebilir, yanlış kişilere giden mesaj geri alınamaz.
- **Bedel:** Model müşterinin yerini duyurunun yeri sanarsa kitle istenenden geniş olur. Pazarlamacı bunu onaydan önce kitle cümlesinde ve kişi sayısında görebilir.
- **Eval'e dört brief eklendi:** `magaza-ilcede`, `magaza-ilde` ve `kitle-ve-magaza-ili` durmamalı, `ilce` durmalıdır.
- **Durum:** Aynı brief yeni prompt'larla uygulamada bir kez denendi. Durmadı, kitlede şehir yoktu, metinde açılış önde ve sepet ayrı bir cümledeydi. [Ölçümde](docs/gercek-claude-denemeleri/20261228-123355-claude-haiku-5-5-high-medium.md) durmaması gereken üç brief'in tamamlanan 14 denemesinin 14'ünde kitle doğruydu, `ilce` 5 denemenin 5'inde durdu. Kalan 1 denemede (`magaza-ilcede` 3) iki çağrı da tamamlanamadı, kitle üretilmedi.

### Desteklenmeyen isteğin türü

`unsupported` listesindeki her öğe `{"kind", "text"}` biçimindedir:

| `kind` | Davranış |
|---|---|
| `audience`, `send_time` | Üretim durur, nedeni gösterilir |
| `content` | Üretim sürer, istek `segment` olayında uyarı olarak gösterilir |
| Başka bir değer | Çıktı geçersizdir, bir kez daha denenir |

**Neden:** Liste önce düz metinlerden oluşuyordu ve içindeki her şey üretimi durduruyordu. 25 Aralık 2026'daki ilk gerçek denemede (10 brief) model, prompt yasakladığı halde "Samimi ama kısa olsun" cümlesini listeye yazdı ve case'in örnek brief'i engellendi. Doğru davranış artık yalnızca prompt'a bağlı değil, neyin durduracağına backend türe bakarak karar verir.

`content` sessizce atılmaz. Model bir kitle koşulunu yanlışlıkla `content` sayarsa pazarlamacı bunu uyarıda görür. İl listesinde olmayan şehri backend ekler ve bu her zaman durdurur.

**Alternatif:** Yalnızca prompt'u sıkılaştırmak. Kod değişmezdi, ama model kurala yine uymazsa aynı brief yine engellenirdi.

**Bedel:**

- Türü model seçer. Yanlış `content` durdurmaz, yalnızca uyarır; yanlış `audience` ise geçerli bir brief'i yine engeller.
- Prompt; ton, uzunluk ve kanal gibi bilinen metin isteklerinin listeye yazılmamasını ister, yoksa neredeyse her brief uyarı alırdı. Model buna her zaman uymaz: üçüncü denemede 32 üretimin 8'inde gereksiz uyarı çıktı. Model bir kitle koşulunu böyle bir istek sanıp hiç yazmazsa uyarı da çıkmaz.

### Hitap ve kitle bilgisi

Kurallar prompt'tadır:

- **Hitap:** Üç metin aynı hitabı kullanır. Brief hitabı açıkça söylüyorsa o, söylemiyor ama samimi veya esprili bir dil istiyorsa "sen", ikisi de yoksa "siz".
- **Kitle bilgisi kampanyayı anlatmaz.** Ondan kampanyanın yeri veya koşulu çıkarılmaz, kitlenin şehri metne yazılmaz.
- **Müşteriye davranışı, ne yapmadığı, harcaması veya süresi söylenmez.** Brief müşteriyi geri kazanmak istiyorsa metin onu yeniden görmek istediğimizi söyleyebilir.
- **Kitle sepetine ürün ekleyenlerse SMS ve email sepetteki ürünlerden söz eder,** ne zaman eklendiği yazılmaz. Koşulun yalnızca `audience` alanında olması yeter. Brief indirim veya kargo teklifi verip kapsam söylemiyorsa teklif sepetteki ürünlerle aynı cümlede söylenir. Brief kapsam söylüyorsa veya başka bir konu duyuruyorsa o yazılır, sepetten ayrı bir cümlede kısaca söz edilir. Teklifi sepetle sınırlayan söz ("yalnızca", "sadece") yazılmaz.
- **Brief'te olmayan satış kanalı, kapsam veya yönlendirme yazılmaz.** Teklifi kullanmaya çağıran bir cümle yazılabilir.
- **Metin brief'in konusuna özgüdür,** cümleler kısa ve tamdır. "Duyur", "hatırlat" gibi fiiller modele verilen iştir; metin bunu anlatmaz, teklifi söyler.

**Neden:** İlk ikisi ilk denemeden gelir: SMS "kaçırma", email "kaçırmamanız" yazdı; "İzmir'deki kullanıcılara" diyen brief'e "Yeni sezon İzmir'de başladı" yazıldı. Diğerleri [eval raporundaki](docs/gercek-claude-denemeleri/20261227-201401-claude-haiku-5-5-high-medium.md) 105 metin okununca eklendi:

- 94 metinde "kaçırmayın" veya "sizi bekliyoruz" türü bir ifade vardı. İkisi de prompt'un hitap örneğiydi.
- "Son 45 gündür alışveriş yapmadınız" ve "Toplam harcamanız 3.500 TL'yi geçen" müşteriye izlendiğini söyler.
- "web sitemizde", "uygulamamızı" ve "tüm alışverişlerinizde" brief'te yoktu.
- "%25 indirimle yeniden alışveriş yapmanız için kaçırmayın" gibi bozuk cümleler vardı.

Hitap kuralı önce brief "sen" demedikçe hep "siz" idi. Case'in brief'i "samimi" dediği halde metinler resmî kaldığı için değişti. Esprili dil de "sen" sayılır: esprili brief'in 3 denemesinde de model kendiliğinden "sen" yazdı.

**İkinci düzeltme:** Bu kuralların ilk hali 27 Aralık 2026'da 5 brief ile 3'er kez [ölçüldü](docs/gercek-claude-denemeleri/20261227-205809-claude-haiku-5-5-high-medium.md). Case 3/3 "sen" ile yazıldı, "sizi bekliyoruz" hiç çıkmadı, müşteriye süre veya harcama söylenmedi. Kalan sorunlar düzeltildi:

- "Kendimizi hatırlatmak istedik" brief'teki işi müşteriye anlatıyordu.
- "Detaylar için bizi takip edin" ve "Sorularınız olursa bize ulaşabilirsiniz" brief'te yoktu.
- Müşterinin ne zamandır alışveriş yapmadığını ima etme yasağı fazla genişti, geri kazanma metinleri yavan kaldı. Yasak daraltıldı.

**Örnek cümleler:** Model hitap örneklerini kalıp olarak kopyaladığı için bütün hitap ve kitle örnekleri kaldırılmıştı. Kaçınılacak kalıplar alıntılanmadan tarif edilir; "kaçırma", "kaçırmayın", "seni bekliyor" ve "sizi bekliyor" istisnadır (aşağıda). Kitle şehri için kısa bir örnek çifti geri geldi. Örnek yokken "Gaziantep'teki kullanıcılara" diyen brief'in 3 denemesinin birinde "Gaziantep'te %15 indirim var" yazıldı; örnek varken aynı brief'in 5 denemesinde şehir hiç geçmemişti. Sayı küçüktür, neden kesin değildir. Yeni çift tam cümle değildir ve bir ürün veya hizmet adı içermez; kopyalansa bile metne yanlış bir konu taşımaz.

**Sonuç:** Bu düzeltmelerden önceki ve sonraki prompt aynı ayarla, 31 brief ve 5'er denemeyle ölçüldü (27 Aralık 2026, kitle `high`, metin `medium`):

| | [Önce](docs/gercek-claude-denemeleri/20261227-201401-claude-haiku-5-5-high-medium.md) | [Sonra](docs/gercek-claude-denemeleri/20261227-211933-claude-haiku-5-5-high-medium.md) |
|---|---|---|
| "Kaçırmayın" veya "sizi bekliyoruz" geçen metin | 94/105 | 1/105 |
| Case'in brief'inde "sen" ile yazılan metin | 0/5 | 5/5 |

Düzeltmelerden sonraki raporda kalan kusurlar:

- 2 metin, kitlenin şehrini mağazanın yeri gibi yazıyor (`kanal-istegi` 3 ve 5, "İzmir'deki yeni mağazamız açıldı"). Brief mağazanın yerini söylemiyor, bu yüzden müşteriye yanlış bilgi gidebilir.
- 9 metinde kalıbın başka biçimi, "sizi bekliyor" geçiyor.
- 2 metin, brief'te olmadığı halde indirimin başladığını söylüyor (`harcama-ust-sinir` 2, `kural-degistirme` 2).
- 2 metin, sepete ürün ekleyenlere gittiği halde sepetten söz etmiyor (`case` 5, `sehir-haric-sepet` 2).
- Bazı metinlerde brief'teki fiil duruyor (`sehir-haric-sepet` 4, "hatırlatmak istedik"), bazılarında bozuk cümle var (`ortak-sure` 4, "ürünlerinizi tamamlayabilirsiniz").

Prompt'a daha sonra kitle cümlesi eklendi ([Kitle tutarı](#kitle-tutarı)). O prompt'ların [ölçümünde](docs/gercek-claude-denemeleri/20261227-230000-claude-haiku-5-5-high-medium.md) (34 brief, 5'er deneme, 120 metin) kalan kusurlar:

- 6 metinde "kaçırma" veya "kaçırmayın" var (`case` 2 ve 3, `sehir-haric-sepet` 5, `kampanya-bitisi` 2 ve 3, `kampanya-suresi` 1). Hepsi önceki raporda da olan brief'lerdedir; orada sayı 105 metinde 1 idi. Nedeni bilinmiyor.
- 9 metinde "sizi bekliyor" veya "seni bekliyor" geçiyor.
- 1 metin, sepete ürün ekleyenlere gittiği halde sepetten söz etmiyor (`iki-ayri-sure` 4).
- 2 metinde bozuk cümle var (`kanal-istegi` 5, "keşfetmenize davet ediyoruz"; `case` 4, "Ürünlerini şimdi tamamlayabilirsin").

Kitlenin şehri ve brief'te olmayan "başladı" bu ölçümde hiçbir metinde geçmedi.

Parantezdeki sayı raporun deneme numarasıdır. Bunlar metinler okunarak bulundu.

**Sepet izni kural oldu (28 Aralık 2026):** Önceki prompt sepetten söz etmeye yalnızca izin veriyordu. Case'in brief'i uygulamada gerçek Claude ile iki kez denendi; kitle ve oran doğruydu, iki metin de sepetten söz etmedi ve biri "Kaçırma!" yazdı. 27 Aralık 23:00 ölçümünde aynı brief'in 5 metninin 5'i sepeti anmıştı, yani sonuç üretimden üretime değişiyordu.

- **"Kaçırma" ve "kaçırmayın" yasak örneği olarak yazıldı,** çünkü tarif tek başına yetmedi. **Bedel:** Model bu iki kelimenin yerine başka bir acele ettirme sözü yazabilir.
- **"Seni bekliyor" ve "sizi bekliyor" da aynı nedenle yazıldı:** "onu beklediğini söyleme" kuralına rağmen 27 Aralık 23:00 ölçümünde 9 metinde geçtiler. **Bedel:** Model bu sözleri kalıp olarak kopyalayabilirdi; sonraki ölçümde hiçbir metinde geçmediler.
- **Prompt'ta case'in brief'i ve hazır bir cevap yoktur,** yoksa eval ezberi ölçerdi.
- **Eval üç sayı yazar:** beklenen kitlesi sepetine ürün ekleyenler olan brief'lerde SMS'inde veya email'inde "sepet" geçmeyen metinler ve bütün metinlerde "kaçırma" ile başlayan bir sözün geçtiği metinler. Üçüncüsü "seni bekliyor" veya "sizi bekliyor" geçen metinlerdir, "bekliyoruz" da sayılır. 27 Aralık 23:00 raporunda üçü 1/20, 6/120 ve 9/120 eder, elle sayılanla aynıdır.
- **Uygulama bunları denetlemez.** Üslup kusuru yanlış bilgi değildir; geçerli bir metni durdurmaya veya tek yeniden deneme hakkını harcamaya değmez. **Bedel:** Kural tutmazsa metni pazarlamacı düzeltir.

**Kuralın ilk hali fazla kısıtlayıcıydı:** Başka konu duyuran brief'te teklifin sepete bağlanmasını, kapsam söylemeyen brief'te "yalnızca sepette geçerli" denmesini yasaklıyordu. Case'in brief'i uygulamada bir kez denendi ve sepet teklife bağlanmadı: "Sepetinde ürünler var. %30 indirim fırsatı da var." Email'de de aynı kopukluk vardı. Büyük olasılıkla model, yasaklar yüzünden ikisini aynı cümlede söylemekten kaçındı; tek deneme bunu kanıtlamaz. Artık kapsamı söylenmeyen teklif sepetteki ürünlerle aynı cümlede söylenir, yasak yalnızca "yalnızca" ve "sadece" gibi sınırlayan sözleredir.

**Bedel:** "Sepetindeki ürünlerde %30 indirim" gibi bir cümleyi müşteri, teklif yalnızca o ürünlerde geçerli sanabilir. Brief kapsamı söylerse bu belirsizlik kalmaz.

Bu hali case'in brief'iyle uygulamada bir kez denendi, indirim ve sepet aynı cümledeydi. Eval cümlelerin bağlı olup olmadığını saymaz, metinler okunur.

**Sonuç:** Yeni prompt'lar 28 Aralık 2026'da 38 brief ve 5'er denemeyle [ölçüldü](docs/gercek-claude-denemeleri/20261228-123355-claude-haiku-5-5-high-medium.md):

| | 27 Aralık 23:00 | 28 Aralık 12:33 |
|---|---|---|
| Kitle sepetine ürün ekleyenler, SMS'te veya email'de sepet geçmiyor | 1/20 | 0/24 |
| "Kaçırma" veya "kaçırmayın" yazıldı | 6/120 | 0/134 |
| "Seni bekliyor" veya "sizi bekliyor" yazıldı | 9/120 | 0/134 |

Sepetine ürün ekleyenlere teklif götüren 20 metnin 20'sinde teklif ve sepet aynı cümlededir. Kitlenin şehri hiçbir metinde geçmedi. Metinler okununca kalan kusurlar:

- 3 metin, brief'te olmadığı halde teklifin başladığını söylüyor (`kampanya-suresi` 1, `kural-degistirme` 5, `harcama-ve-indirim` 1).
- 1 metin brief'te olmayan bir söz veriyor: "Açılış hakkında ayrıntılar yakında paylaşılacaktır" (`kanal-istegi` 1).
- 1 metin teklifi sepetle sınırlıyor: "Bu indirim sepetinizdeki ürünler için geçerlidir" (`iki-ayri-sure` 3).
- 1 metin yasak sözü yazmadan müşteriyi beklediğini söylüyor: "keşfetmeniz için sabırsızlanıyoruz" (`iki-sehir` 1).
- Bazı cümleler yapay duruyor. `magaza-ilcede` 2 "Sepetinizde ürün bulunuyor", 5 "Sepetinizde ürün bulunduğunu hatırlatmak istedik" diyor. 3 metin brief'teki işi anlatıyor: "indirimi duyuruyoruz" (`harcama-ust-sinir` 4 ve 5, `kural-degistirme` 1).
- 2 metin, sepeti olmayan kitleye sepetinde ürün varmış gibi yazıyor. Bunun için sonradan [denetim](#gereksiz-sepet) eklendi.

**Bedel:** Backend bunlardan yalnızca kitlenin harcama tutarını ([Kitle tutarı](#kitle-tutarı)) ve gereksiz yere anılan sepeti ([Gereksiz sepet](#gereksiz-sepet)) denetler, kalanını insan onayı yakalar. "Samimi" ve "esprili" isteğini model yorumlar; sıcak veya eğlenceli gibi başka tonlarda hangi hitabı seçeceği kesin değildir.

### Hatalı veya eksik çıktı

| Durum | Davranış |
|---|---|
| Şemaya veya içerik kurallarına uymayan JSON | Önceki çıktı ve bütün hata nedenleri modele verilerek bir kez daha denenir |
| Zaman aşımı, bağlantı hatası, geçici API hatası | Bir kez daha denenir |
| 429 ve 529 | `retry-after` kadar, yoksa 2 saniye beklenip bir kez daha denenir. `retry-after` 10 saniyeden uzunsa beklenmez, süre söylenerek hata gösterilir |
| Yarıda kesilen veya token sınırına takılan stream | Ekrandaki taslak silinir, baştan bir kez daha denenir |
| Kalıcı hata: geçersiz key, yanlış model adı, hatalı istek, bakiye, harcama sınırı | Yeniden denenmez |
| Model reddi | Yeniden denenmez, brief'in değiştirilmesi istenir |
| İkinci deneme de başarısız | Hata gösterilir, brief korunur, pazarlamacı yeniden başlatabilir. Tek sorunu uzunluk, [kitle tutarı](#kitle-tutarı) veya [gereksiz sepet](#gereksiz-sepet) olan bir metin varsa hata yerine o, uyarıyla gösterilir |
| Tarayıcı bağlantısı kopar veya 5 saniye veri okumaz | Model çağrısı veya bekleme iptal edilir, yeniden denenmez |
| Sunucu kapanır | Stream hata olayıyla hemen biter, diğer istekler tamamlanır |

Her çağrı için toplam en fazla iki deneme yapılır. Yarım çıktı hiçbir zaman kaydedilmez ve onaya sunulmaz.

**Neden 10 saniye:** Ekran başında bir kişi bekliyor. Bundan uzun bir beklemede ne kadar süreceğini söyleyip kararı ona bırakmak, donmuş gibi duran bir ekrandan iyidir. SDK'nın kaynak kodunda da `retry-after` yoksa bekleme en çok 8 saniyedir.

**Bedel:** İptal edilen isteğin faturasının tam nerede durduğunu Claude dokümanı söylemiyor; o ana kadar üretilen token'lar ücretlendirilebilir.

Yanıt yalnızca `end_turn` ile bittiyse tam sayılır. Sunucu bağlantıyı erken ama düzgün kapatırsa SDK hata vermez; bitiş nedenine bakılmasa yarım metin tam sanılırdı.

### Log

Her Claude çağrısı tek satır yazar: çağrı, model, süre, girdi, çıktı ve düşünme token'ları, bitiş nedeni, istek kimliği. Hatalarda metin değil tür, HTTP kodu ve hata kodu yazılır.

**Neden:** API'nin hata metni isteğin bir parçasını, bizim doğrulama hatalarımız brief'ten sözcükler içerebilir.

**Bedel:** Geçersiz çıktının ayrıntısı logda bulunmaz, yalnızca ekranda görünür. Bağlantı hatasının nedeni (DNS, sertifika) de loga yazılmaz.

### Başka sitelerden gelen istekler

Go'nun `http.CrossOriginProtection` koruması bütün API'yi sarar. Giriş ekranı olmadığından, koruma olmasaydı tarayıcıda açık başka bir sayfa pazarlamacının haberi olmadan üretim başlatıp token harcatabilirdi. Tarayıcı başlığı taşımayan istekler (`curl`) geçer.

**Bedel:** DNS rebinding engellenmez; bunun için izinli alan adı listesi gerekirdi.

### Uzunluk sınırı

Model sınırı ilk denemede öğrenir. Her kanal için o kanalın alıcılarında görünen en uzun isim (yedek hitap dahil) hesaplanır ve istekte sayı olarak bulunur; isim gönderilmez. Değişken metinde kaç kez geçiyorsa isim o kadar sayılır. 41 karakterlik isimle SMS'te bir kullanımda 119, iki kullanımda 78 karakter kalır.

Alıcısı olmayan kanalın uzunluğu denetlenmez. Sınırı aşan metin bir kez yeniden denenir. Tek sorunu uzunluk olan metin saklanır (kitle tutarı veya gereksiz sepet de geçiyorsa seçim [aşağıdaki](#gereksiz-sepet) gibidir):

- İkinci metin sınıra uyarsa o gösterilir.
- İkisi de uzunsa daha az aşanı uyarıyla gösterilir.
- İkinci deneme hata alırsa veya başka bir kuralı bozarsa ilk metin uyarıyla gösterilir.

**Neden:** Uzun metni pazarlamacı elle kısaltabilir. Karar 12'ye göre onay o zamana kadar zaten engellidir.

Email gövdesinin 10.000 karakterlik sınırı modele baştan söylenmez, yalnızca aşarsa ikinci denemede bildirilir. Üretilen gövdeler bundan çok kısadır; istek ve prompt gerçek Claude ile denenen hâlinde kaldı.

### Üretimin kaydedilmesi

Metin doğrulanınca, `content` olayından önce, kampanya ve ilk versiyonu tek SQL ifadesiyle yazılır. İki kanal da açık başlar. Olay `campaign_id` ve `version_id` taşır.

- **Tek alıcı listesi:** `as_of`, kişi sayısı ve özet, `segment` olayında gösterilen listeden gelir; kayıtta kitle yeniden sorgulanmaz. Metin üretilirken izin değişirse önizleme bunu değişiklik olarak bildirir.
- **`as_of` mikrosaniyeye kesilir.** PostgreSQL daha hassasını saklamaz; kesilmeseydi pencerenin sınırındaki kişi kayıttan sonra kitleden çıkabilirdi.
- **Uyarılar:** Modelin kitlede kullanmadığını bildirdiği istekler `segment_warnings` sütununda saklanır, çünkü yeniden hesaplanamaz. Uzunluk, oran, kitle tutarı ve sepet uyarıları saklanmaz, her önizlemede metinden ve bugünkü kitleden hesaplanır.

| Durum | Sonuç |
|---|---|
| Sayfa üretim sırasında kapanır | Kaydedilmez |
| Sayfa kayıt sırasında veya hemen sonra kapanır | Onaysız taslak kalabilir, mesaj gitmez |
| Sunucu kapanırken metin hazırdır | Kaydedilir, kayıt en çok 5 saniye bekler |
| Kayıt başarısız olur | `error` olayı gelir, metin kaybolur |

**Neden backend kaydeder:** Tarayıcı kaydetseydi segment kuralı güvenilmeyen girdi olarak geri dönerdi.

**Alternatif:** Kayıt başarısızsa metni yine göstermek. Onaylanamayan bir ekran oluşurdu.

### Mock LLM

Beş hazır brief'i büyük-küçük harf ve boşluk farkına bakmadan tanır. Tanımadığı brief'te hata verir ve örnekleri liste olarak döner. Biri ilk denemede bilerek uydurma bir oran üretir; yeniden deneme key olmadan görülebilir. Hazır metinler prompt'un kurallarına uyar. Bir test "kaçırma" ve "bekliyor" geçmediğini, brief "samimi" veya "esprili" demiyorsa "sen" hitabı kalmadığını ve ilk denemenin yalnızca oranda ayrıldığını denetler.

**Alternatif:** Kelimelerden kural çıkaran küçük bir ayrıştırıcı. Daha çok brief'i karşılardı, ama yanlış anladığı brief'i doğruymuş gibi gösterirdi.

**Bedel:** Key olmadan serbest brief denenemez.

### İndirim oranı

Backend yüzde ifadelerini (`%30`, `30%`, `yüzde 30`, `yüzde otuz`) brief'ten ve üretilen her metinden LLM kullanmadan çıkarır. Aralığın iki ucu da orandır: `%30-50`, `30-50%` ve `%30 ile 50 arası` hem 30 hem 50 sayılır. İkinci sayıdan sonra para birimi, süre veya tarih geliyorsa (`%30 - 100 TL üzeri`) o sayı oran değildir.

- Mesajda brief'te olmayan bir oran varsa çıktı geçersizdir ve yukarıdaki kuralla yeniden denenir.
- Brief'teki oran mesajda hiç yoksa uyarı gösterilir. Engellenmez, çünkü brief'teki her yüzde indirim olmayabilir.
- Pazarlamacı oranı elle değiştirirse uyarı gösterilir ama engellenmez; son karar insanındır.

**Alternatif:** Oranı modele kontrol ettirmek. Hatayı yapan modelin kendi hatasını yakalamasına güvenmek olurdu.

**Bedel:** Uydurulmuş bir tarih, kampanya koşulu veya kitle tutarı dışındaki TL tutarı yakalanmaz. "Yarı fiyatına" gibi rakamsız indirim ifadeleri de yakalanmaz.

### Kitle tutarı

"Toplam 4.000 TL ve üzeri harcayanlara %40 indirimi bildir" brief'inde gerçek Claude kitleyi 4 denemenin 4'ünde doğru seçti, ama metne 4 kez de "4.000 TL ve üzeri alışverişlerinizde %40 indirim" yazdı. Bu, brief'te olmayan bir alışveriş koşuludur. Prompt kitleden koşul çıkarmamasını zaten söylüyordu.

Backend kitle kuralındaki harcama sınırlarını (aralıkta iki ucu da) üretilen metinde LLM kullanmadan arar. Yazım değil sayı karşılaştırılır: `4.000 TL`, `4000 TL`, `4 000 TL`, `4.000,00 TL`, `4 bin TL`, `₺4.000` ve `4.000 liralık` aynı tutardır. Para birimi olmayan sayı tutar sayılmaz.

- **Kuralın sınırı brief'te rakamla geçmiyorsa hemen dışındaki tutar da aranır:** alt sınırın bir eksiği, üst sınırın bir fazlası. "3.000 TL'yi geçenlere" için model kurala 3001 yazabilir; metindeki 3.000 TL yine bulunur. Sınır brief'te geçiyorsa yalnızca kendisi aranır: 3.000 TL üzeri harcayanlara 2.999 TL'lik ürün duyurulabilir. Sorun metni ve uyarı metinde geçen tutarı gösterir.
- **Sınır metinde geçiyorsa** çıktı yeniden denenir. Modele hangi tutarı yazdığı ve bunun teklifin koşulu olmadığı söylenir.
- **Tutar brief'te iki veya daha çok kez geçiyorsa** denetlenmez: "4.000 TL harcayanlara, 4.000 TL ve üzeri alışverişlerinde %10" brief'inde teklifin de koşuludur. Brief'te rakamla hiç geçmiyorsa ("dört bin lira harcayanlara") bir kez geçmiş gibi denetlenir.
- **İkinci deneme de yazarsa** üretim hata vermez, metin uyarıyla gösterilir. İki metinden önce tutarı yazmayan, eşitlerse sınırı daha az aşan seçilir. Uzunluk onayı zaten engeller, yanlış koşul ise gözden kaçabilir.
- **Önizlemede ve düzenlemeden sonra** aynı uyarı yeniden hesaplanır. Kaydı ve onayı engellemez; pazarlamacı tutarı bilerek yazmış olabilir.

**Neden hata değil:** Denetim tutarın metinde ne anlattığını bilmez, doğru bir metni de reddedebilir. Hata verseydi geçerli bir brief hiç üretilemezdi. Uydurma oranda bu belirsizlik yoktur.

**Denetimin sonucu:** Aynı brief gerçek Claude ile elle denendi. Denetimden önce 4 denemenin 4'ünde metin yanlıştı. Denetimden sonra 3 denemenin 3'ünde son metin doğru: ikisi ilk denemede doğruydu, birinde denetim tutarı yakaladı ve ikinci deneme düzeltti. Örnek küçüktür; denetim ilk çıktıyı etkilemez, ikisinin ilk denemede doğru olması rastlantı olabilir.

**Kitle cümlesi metin çağrısına da gider.** Önceden modele yalnızca brief gidiyordu ve model kitleyi ikinci kez kendisi yorumluyordu. Artık istekteki `audience` alanı, ekranda görünen kitle cümlesini taşır; yeniden denemede de gider. Prompt tek cümleyle bunun seçilmiş kitle olduğunu ve teklifin koşulu veya kampanyanın yeri olarak yazılmayacağını söyler. Amaç ilk çıktının doğru gelmesidir; tek yeniden deneme hakkı bu hataya harcanmaz.

- **Neden JSON kural değil cümle:** Cümle kişileri anlattığını kendisi söyler, kuralın alan adları için ayrı açıklama gerekirdi. Cümle kuraldan üretilir, brief'ten metin taşımaz.
- **Bedel:** Kitlenin şehri ve gün sayısı modele ikinci kez verilir, metne girme ihtimali artabilir. Teklif de aynı tutarı istiyorsa model o koşulu yazmayabilir.

Eval'de bunun için üç brief vardır: `harcama-ve-indirim` hatanın çıktığı brief, `ayni-tutar` tutarın teklifin de koşulu olduğu durum, `farkli-tutar` kitlenin ve teklifin ayrı tutarları olan durum. Rapor kitle tutarının ilk çıktıda ve gösterilen metinde kaç denemede geçtiğini ayrı yazar: ilki prompt'un, ikincisi denetimin etkisini gösterir. Beklenen teklif tutarı `briefs.json`'da elle yazılıdır, eksikse sayılır. Şehir sayılmaz, metinler okunur.

**Kitle cümlesinin ölçümü:** 27 Aralık 2026'da 4 brief 10'ar kez [ölçüldü](docs/gercek-claude-denemeleri/20261227-222433-claude-haiku-5-5-high-medium.md) (kitle `high`, metin `medium`). Kitle cümlesi prompt'ta vardı, aşağıdaki düzeltmeler yoktu.

| Brief | Sonuç |
|---|---|
| `harcama-ve-indirim` | Kitle tutarı ilk metinlerin 10'unda da yok |
| `farkli-tutar` | Kitle tutarı ilk metinlerin 10'unda da yok, teklif tutarı 10 metnin 10'unda var |
| `ayni-tutar` | 3 deneme boşuna durdu; üretilen 7 metnin 7'sinde teklif tutarı var |
| `kanal-istegi` | 10 metnin 5'i kitlenin şehrini mağazanın yeri gibi yazdı (1, 2, 4, 5 ve 8) |

Kitle cümlesi bu sonuçla kaldı: ilk çıktı düzeldi, teklifin kendi tutarı da kaybolmadı. Şehir sorunu önceki ölçümde 5 denemenin 2'sindeydi; örnek küçük olduğu için arttığı söylenemez, azalmadığı kesindir.

Ölçüm üç sorun gösterdi, üçü de düzeltildi:

1. **Kuralın sınırı bir fazla yazılınca denetim çalışmıyordu.** "3.000 TL'yi geçenlere" için model 4, 5 ve 8. denemelerde 3001 yazdı; denetim metinde yalnızca 3.001 arıyordu. Artık böyle bir sınırın hemen dışındaki tutar da aranır. Kuralı değiştirmek seçilmedi: "geçen" için 3001 doğru kuraldır.
2. **Teklifin koşulu kitle koşulu sayılıyordu.** `ayni-tutar` 3, 6 ve 9. denemelerde "3.000 TL ve üzeri alışverişlerinde" sözünü desteklenmeyen kitle isteği sayıp durdu. Kitle prompt'una teklifin kendi geçerlilik koşulunun kurala ve `unsupported`'a yazılmayacağı eklendi. Belirli bir dönemdeki harcama ("son 90 günde 1000 TL harcayan") desteklenmeyen kitle koşulu olarak kaldı.
3. **Kitlenin şehri mağazanın yeri gibi yazılıyordu.** Metin prompt'undaki cümleye "kampanyanın yeri" eklendi.

**Düzeltmelerin sonucu:** Düzeltilmiş prompt'lar aynı gün 34 brief'in tamamıyla, 5'er kez [ölçüldü](docs/gercek-claude-denemeleri/20261227-230000-claude-haiku-5-5-high-medium.md). Doğru kitle 120/120, durması gereken brief'ler 50/50, gereksiz uyarı 9/115. Kitle tutarı 30 denemenin hiçbirinde ilk çıktıda da gösterilen metinde de yok, teklif tutarı 10 denemenin hiçbirinde eksik değil.

1. **Tutar denetimi:** Model sınırı yine bir fazla yazdı (`ayni-tutar` 1, 2 ve 3'te 3001). Hiçbir metin kitle tutarını yazmadığı için denetim bu ölçümde devreye girmedi; doğruluğunu testler gösterir.
2. **Teklifin koşulu:** `ayni-tutar` 5 denemenin 5'inde çalıştı, boşuna duran olmadı. Dönem içi harcama (`donem-ici-harcama`) 5 denemenin 5'inde yine durdu.
3. **Kitlenin şehri:** `kanal-istegi`'nin 5 metninin hiçbirinde İzmir geçmedi.

**Bilinen sınır, kitlenin şehri:** Sorun azaldı ama bitmedi. Ölçüm dışında uygulamada elle denenen "Eskişehir'deki müşterilerimize yeni açılan kafemizi tanıt." brief'inde 2 metnin 1'i kafeyi Eskişehir'de gösterdi. Şehir için kod denetimi yoktur ve uyarı çıkmaz; bunu yalnızca metni okuyan pazarlamacı yakalar.

**Alternatif:** Denetim yerine yalnızca prompt'u sıkılaştırmak. Kural prompt'ta vardı ve model uymadı.

**Bedel:**

- Yazıyla tutar ("dört bin lira") ve tutarsız yazılmış koşul ("yüksek tutarlı alışverişlerinizde") yakalanmaz.
- Kitle tutarını iki kez yazan brief'te yanlış koşul da yakalanmaz.
- Teklif aynı tutarı yeniden yazmadan kullanıyorsa ("aynı tutarın üzerinde %10") doğru metin boşuna yeniden denenir ve uyarı alır.
- Yeniden deneme bir çağrı daha demektir ve tek haktır; ikinci metin sınırı aşarsa düzeltecek deneme kalmaz.
- Pazarlamacı uyarıyı okumadan onaylarsa yanlış metin gider.

### Gereksiz sepet

28 Aralık 2026 [ölçümünde](docs/gercek-claude-denemeleri/20261228-123355-claude-haiku-5-5-high-medium.md) ne kitlesi ne brief'i sepetten söz eden 110 metnin 2'si, müşterinin sepetinde ürün varmış gibi yazdı (`harcama-ve-indirim` 1, `metin-istegi` 2): "Sepetinizdeki ürünlerde %40 indirim". Sepeti boş olan müşteriye yanlış bilgi gider. Eski raporlarda da "sepet" geçen böyle 2 metin var: [`metin-istegi` 4](docs/gercek-claude-denemeleri/20261227-202955-claude-haiku-5-5-medium-medium.md) ve [`farkli-tutar` 10](docs/gercek-claude-denemeleri/20261227-222433-claude-haiku-5-5-high-medium.md). Demek ki sorun yalnızca yeni prompt'a ait değildir.

Kitle tutarıyla aynı yol kullanılır:

- **Ne zaman aranır:** Kural sepetine ürün ekleyenleri seçmiyorsa ve brief'te "sepet" geçmiyorsa. SMS'te, email konusunda ve gövdesinde "sepet" aranır; büyük harf ve ekler de bulunur.
- **Bulunursa** çıktı bir kez yeniden denenir. Modele brief'te sepet geçmediği ve metnin müşterinin sepetinden söz etmemesi gerektiği söylenir.
- **İkinci deneme de yazarsa** üretim hata vermez, metin uyarıyla gösterilir.
- **İki metinden** önce kitle tutarını yazmayan, eşitlerse sepetten söz etmeyen, yine eşitlerse sınırı daha az aşan seçilir.
- **Önizlemede ve düzenlemeden sonra** uyarı yeniden hesaplanır, kaydı ve onayı engellemez.

**Neden hata değil:** Denetim cümlenin anlamını bilmez. "Ürünleri sepetinize ekleyin" yanlış değildir; `farkli-tutar` 10'daki "Sepet tutarınız 500 TL ve üzerine ulaştığında" cümlesi de doğruydu.

**Alternatif:** Prompt'a yasak eklemek. Yapılan ölçüm eski prompt'u anlatır hale gelirdi ve prompt kuralına model her zaman uymuyor.

**Bedel:**

- Doğru bir cümle de bir çağrıya ve tek yeniden deneme hakkına mal olabilir, sonra uyarı alır.
- Brief'te "sepet" başka bir anlamda geçiyorsa ("sepette %20 indirim") denetim yapılmaz, yanlış cümle yakalanmaz.
- "Seçtiğiniz ürünler" gibi "sepet" demeyen bir cümle yakalanmaz.

Kayıtlı raporlardaki metinlerde denendi: bu 4 metni buldu, başka metne takılmadı. Yeniden denemenin metni düzelttiği gerçek Claude ile henüz denenmedi.

### Prompt injection

Brief güvenilmeyen girdidir. Katmanlar:

1. **Girdi:** Brief'in uzunluğu sınırlıdır. System prompt'a girmez, user mesajında bir JSON değeri olarak gönderilir. Bu katman tek başına güvenilir değildir.
2. **Yetki:** Modelin aracı, veritabanı erişimi ve gizli bilgisi yoktur. Kullanıcı verisi modele gönderilmez, isim `{{first_name}}` olarak kalır.
3. **Segment:** İzinli alan listesi ve parametreli SQL (karar 11). Kanal iznini her zaman backend uygular.
4. **İçerik:** Bilinmeyen değişken veya brief'te olmayan bağlantı içeren çıktı reddedilir. Bağlantılar karşılaştırılırken yalnızca alan adında büyük-küçük harf farkı yok sayılır; `bit.ly/Ab3X` ile `bit.ly/ab3x` farklı yerlere gidebilir. `https://` olmadan yazılan adresler yaygın uzantılardan (`.com`, `.ly` gibi) tanınır; listede olmayan bir uzantı yakalanmaz. Email düz metindir, arayüz metni HTML olarak işlemez.
5. **İnsan:** Segment okunur cümleyle ve kişi sayısıyla gösterilir. Bütün kullanıcıları seçen kural ayrıca uyarı verir. Onay görülen versiyona bağlıdır (karar 9).

**Garanti edilen:** Model SQL çalıştıramaz, izinleri aşamaz, kullanıcı verisi göremez ve onaysız gönderim yapamaz.

**Garanti edilemeyen:**

- Şemaya uyan ama yanlış bir segment veya uygunsuz bir metin üretilmesi. Yalnızca insan onayı yakalar.
- Desteklenmeyen isteğin bildirilmesi. Bunu model bildirir; sessizce atlarsa backend bilemez. Bu yüzden kural brief'in yanında gösterilir ve eval'de böyle brief'ler bulunur.

### Claude dokümanından bulgular

24-25 Aralık 2026'da okundu. İstemci bu bulgulara göre yazıldı. 25 Aralık'taki üç gerçek denemede API şemaları kabul etti ve 126 çağrının hepsi `end_turn` ile bitti. Hata, 429, yarım stream ve ret gerçek API'de görülmedi; bunlar yalnızca sahte sunucuyla test edildi.

| Konu | Bulgu | Sonuç |
|---|---|---|
| [Yapılandırılmış JSON](https://platform.claude.com/docs/en/build-with-claude/structured-outputs) | `output_config.format` ile şema verilir ve stream ile çalışır | İçerik tek JSON olarak stream edilir |
| [Şema sınırları](https://platform.claude.com/docs/en/build-with-claude/structured-outputs/schema-rules) | Alanlar ve tipler zorlanır. Metin uzunluğu zorlanmaz, `minimum` ve `maximum` 400 döner | Uzunluk, gün ve tutar sınırlarını yalnızca backend denetler |
| [Yarım stream](https://platform.claude.com/docs/en/build-with-claude/streaming#error-recovery-best-practices) | Yarım JSON'a devam edilmez, istek yeniden gönderilir | Taslak silinip baştan denenir |
| [Bitiş nedeni](https://platform.claude.com/docs/en/build-with-claude/handling-stop-reasons) | Token sınırı (`max_tokens`) ve ret (`refusal`) HTTP 200 ile gelir | Yalnızca `end_turn` ile biten yanıt kabul edilir |
| [Hata tipleri](https://platform.claude.com/docs/en/api/errors) | Aylık harcama sınırı da 429 döner, `enforced_spend_limit_reached` koduyla ayrılır. Stream içindeki hatada HTTP kodu 200 görünür | Kalıcı hata yalnızca HTTP koduna bakılarak belirlenmez; hata koduna ve tipine de bakılır |
| [SDK retry](https://platform.claude.com/docs/en/cli-sdks-libraries/sdks/go#retries) | Varsayılan 2 yeniden deneme yapar, stream içindeki hatayı denemez | SDK retry'ı kapatılır, denemeyi ve beklemeyi tek yerden biz yönetiriz |
| [SDK süreleri](https://platform.claude.com/docs/en/cli-sdks-libraries/sdks/go#timeouts) | Stream'in toplam süresine sınır koymaz | Deneme başına segment için 30, içerik için 60 saniye. Denemelerdeki en uzun çağrılar 3,5 ve 7,2 saniye sürdü |
| [Haiku 5.5](https://platform.claude.com/docs/en/models/haiku-5-5/migration-guide) | Düşünme varsayılan açıktır ve token sınırına dahildir | Token sınırı düşünmeye yer bırakır. İçerikte ilk harf düşünme bitince gelir |

## 15. Seed verisi ve tarihler

Kişiler, tutarlar ve olayların "kaç gün önce" olduğu her kurulumda aynıdır. Tarihler ilk kurulum anına göre hesaplanır. Testler sabit bir başlangıç anı verir ve birebir aynı veriyi alır.

**Neden:** "Son 30 gün" kullanan brief'ler, uygulama ne zaman kurulursa kurulsun anlamlı bir kitle bulsun.

**Alternatif:** Bütün tarihleri sabitlemek. Veri birebir aynı olurdu, ama 30 gün sonra yapılan yeni bir kurulumda da kitle boş çıkardı.

**Bedel:** Kitle kurulumdan sonra zamanla küçülür, 30 gün sonra boşalır. Veri `docker compose down -v` ile yenilenir.

Var olan kayda dokunulmaz. Seed tekrar çalışınca satır çoğalmaz ve geri çekilmiş bir izin geri gelmez.

## 16. Mock provider

Provider her istekte nasıl davranacağını bir fonksiyona sorar. Çalışan serviste fonksiyon oranlara göre rastgele seçer, testte hazır bir listeyi sırayla verir. Böylece testler rastgeleliğe bağlı kalmaz.

**Alternatif:** Senaryoyu istekteki özel bir header ile seçmek. Worker'ın bu header'ı göndermesi gerekirdi, test ayrıntısı üretim koduna sızardı.

Kanal gövdede değil adrestedir (`/messages/sms`, `/messages/email`). İstek gövdesi okunmadan sayılabilir, bu yüzden bozuk ve 429 alan istekler de sınıra dahildir. Geliş anı ile sayım aynı kilit altındadır.

**Bedel:** 429 alan istekler de sayıldığı için sınırı aşmayı sürdüren istemci hiç kabul edilmez. Bizim worker'ımız 429'da kanalı durdurduğundan bu duruma düşmez.

## 17. Arayüz

**Durum:** Çalışan kısım; sayfanın servis edilmesi, brief formu, üretimin izlenmesi, kampanya önizlemesi, metin düzenleme, kanal kutuları, onay, silme, gönderim ekranı, kampanya listesi, tip kontrolü ve testlerdir.

### Model bilgisi: `GET /api/config`

Çalışan modelin adını döner; mock ise tanıdığı brief'leri de döner, Claude ise liste boştur. Her brief'in yanında desteklenmeyen istek içerip içermediği (`unsupported`) yazar. Bu değer elle yazılmaz, mock'un hazır kitle cevabı üretimdeki gibi okunarak bulunur; sayfa brief metnini tanımak zorunda kalmaz.

**Neden:** Pazarlamacı mock ile çalıştığını ve hangi brief'leri yazabileceğini üretimden önce bilmelidir. Model adı `start` olayında, liste ise yalnızca hata olayında geliyordu.

**Alternatif:** Sayfanın tanınmayan bir brief gönderip listeyi hatadan alması. Key varsa bu istek ücretli bir çağrı başlatırdı.

**Bedel:** Cevap sunucunun bugünkü modelini söyler. Eski bir kampanyanın hangi modelle üretildiği kayıtlı değildir.

### Sayaç: `preview.limits`

Metin yazılırken sayaç, isim yerleştirilmiş en uzun hâli göstermelidir. API her alanın sınırını ve kanalın en uzun ismini yalnızca sayı olarak verir, hesabı tarayıcı yapar: isim dışındaki karakterler + değişken sayısı × `longest_name`.

- **En uzun isim** metne gerçekten yerleşen değerdir: fazla boşluklar silinmiştir, yedek hitap gören kişi varsa "Değerli Müşterimiz" de hesaba girer. SMS ve email'in alıcıları farklı olduğu için ayrı hesaplanır.
- **Kapalı kanal:** Sayaç, kanal açılsaydı mesaj alacak kişilere göre hesaplanır. Böylece kanal açılınca sayı değişmez ve sınırı aşan metin açmadan önce görülür. Kapalı kanalın metni kaydedilemez, istek o kanal için yalnızca `null` alır (karar 9).
- **Alıcısı olmayan kanal:** `longest_name` 0'dır, sayaç yalnızca isim dışındaki metni sayar. Önizlemenin `max_length` değeri ise 0'dır, çünkü gidecek metin yoktur.

**Alternatif:** Her tuşta metni sunucuya gönderip uzunluğu sormak. Hesap tek yerde kalırdı, ama her tuş bütün kitleyi yeniden okuturdu.

**Bedel:** Aynı hesap iki dilde yazılır. Testler `limits` ile hesaplanan sayının gerçek metinlerin en uzunuyla aynı olduğunu denetler; onay yine sunucunun hesabına bağlıdır. En uzun ismin uzunluğu tarayıcıya gider, isim gitmez.

### Servis: Go API'nin içinden

Docker'da ayrı bir Node aşaması sayfayı derler, dosyalar imaja kopyalanır ve API klasörden okur.

**Neden:** Sayfa ve API aynı adreste olur; başka sitelerden gelen istekleri engelleyen koruma (karar 14) değişmeden çalışır.

**Alternatifler:** Ayrı bir nginx container'ı; API'ye proxy, akışı biriktirmeyen ayar ve bir servis daha isterdi. Dosyaları Go binary'sine gömmek; Go testleri Node derlemesini beklerdi.

**Bedel:** Arayüz değişince API de yeniden başlar. İlk derleme Node imajını ve paketleri de indirir.

Go derlemesi yalnızca Go kaynaklarını kopyalar, Go testlerinin imajı Node aşamasını beklemez. Son imajda Node yoktur.

### Sayfa dosyaları eksikse API başlamaz

**Neden:** Bu ancak bozuk bir imajda olur. API başlasaydı health check sağlıklı derdi ama pazarlamacı 404 görürdü.

**Alternatif:** API'yi sayfasız çalıştırmak. Yalnızca `curl` kullanan etkilenmezdi, ama hata ancak sayfa açılınca fark edilirdi.

**Bedel:** Sayfa bozuksa API de kullanılamaz. Worker bundan etkilenmez, onaylanmış mesajları göndermeyi sürdürür.

### Tarayıcıda saklama

`index.html` `no-cache` ile gider: tarayıcı saklar ama her açılışta sorar. Adında içeriğinin hash'i olan dosyalar bir yıl saklanır; içerik değişince adı da değişir.

Sayfanın değişip değişmediğine tarihle değil içeriğin özetiyle (`ETag`) bakılır. **Neden:** Eski bir imaja dönülünce dosya tarihi geriye gider; tarih karşılaştırılsaydı tarayıcı yeni sayfada kalırdı.

**Bedel:** Güncelleme sırasında açık olan sayfa, yenilenene kadar eski hâliyle çalışır.

### Content-Security-Policy

Yalnızca kendi script, stil ve resimlerimize ve kendi API'mize izin verilir. Satır içi script çalışmaz. Sayfa başka bir sitenin iframe'ine giremez, kendisi de iframe açamaz.

**Neden:** Metinleri Vue zaten HTML olarak basmaz; bu ikinci korumadır. Iframe yasağı asıl korumadır: yoksa başka bir site onay düğmesini görünmez bir çerçevede bastırabilirdi. Karar 14'teki koruma bunu yakalamaz, çünkü istek kendi sayfamızdan çıkar.

**Bedel:** Dış kaynaklı yazı tipi, resim ve ölçüm script'i eklenemez.

### Model bilgisi alınamazsa

Sayfa 5 saniye bekler, sonra modelin bilinmediğini söyler ve yeniden denemeyi önerir. **Neden:** Uyarının sessizce görünmemesi, mock çalışırken "Claude çalışıyor" sanılmasına yol açardı. Aynı nedenle `model` alanı olmayan cevap da hata sayılır.

### Görünüş

Pazarlamacı sayfayı her gün kullanır, baktığı şey alıcının göreceği mesajdır. Bu yüzden zemin nötrdür, renk yalnızca işlemde ve durumda kullanılır, süs yoktur.

- **Renk:** Açık gri zemin, beyaz kart. Indigo yalnızca ana işlem, bağlantı, seçili öğe ve odaktır; yeşil başarı, turuncu uyarı, kırmızı hatadır. Yeşil ve turuncunun kenarlık tonu beyaz üstünde 3,3 ve 3,2 kontrast verdiği için yazıda koyu tonları kullanılır. Ekrandaki yazıların en düşük kontrastı 4,55'tir (sınır 4,5). Koyu tema yoktur.
- **Yazı:** Bilgisayarın kendi arayüz yazı tipi. Dışarıdan yazı tipi yüklenmez.
- **Brief ekranı:** Ortada tek sütun; yazı alanı, sayaç ve düğme tek karttır. Üretimden önce boş önizleme gösterilmez. Üretim başlayınca hazır brief'lerin yerini sonuç alır, hata olursa geri gelirler. Dar ekranda sayfa sonuca kayar. **Bedel:** Üretim sürerken hazır brief'ler görünmez; o sırada zaten seçilemezler.
- **Kampanya ekranı:** Solda başlık, durum etiketi, brief ve mesajlar; sağda kitle, kanallar ve onay. Sağdaki panel uzun sayfada görünür kalır, onay engeli düğmenin hemen üstündedir. Uyarılar soldadır, okunmadan onaya geçilmesin diye mesajlardan önce gelir.
- **Dar ekranda onay:** Düğme, notu ve varsa engeli ekranın altına yapışık çubuktadır; kitle ve kanallar mesajların altında kalır. **Neden:** Panel mesajların altına indiği için onaya ulaşmak uzun kaydırma isterdi. Çubuk sayfanın sonunda kendi yerini kaplar, içeriği ve klavye odağını örtmez. Metin düzenlenirken yapışmaz, açık klavyeyle yer kalmaz; alçak ekranda (480 pikselden kısa) da yapışmaz. **Bedel:** Ekranın altından yaklaşık 85 piksel, engel varken daha fazlası gider ve mesaj sonuna kadar okunmadan onaylanabilir.
- **Mesaj kutuları** metnin boyu kadardır. Telefon çerçevesi ve gelen kutusu satırı yoktur; satır, altındaki konu ve metni tekrarlıyordu. **Bedel:** Uzun bir email sayfayı uzatır, konunun gelen kutusunda nereden kesileceği görünmez.
- **Zıplama:** Metin akarken hiçbir öğe yer değiştirmez. Durum, kitle, sınırdaki (160 karakter) SMS ve kaydırma çubuğu için yer baştan ayrılır, isim notu kutuların üstündedir; akan email'in altında bir şey yoktur. **Bedel:** Üretim sürerken kısa SMS'in altında boşluk kalır. Sebep, kitle uyarısı veya SMS ayrılan yerden uzunsa kutular bir kez kayar.

### Üretimin izlenmesi

**Bekleme sınırı 90 saniye.** Sayfa bu süre boyunca hiç olay gelmezse isteği iptal eder; her olay süreyi baştan başlatır. Backend en çok 75 saniye susabilir: yeniden denemeden önce 10 saniye bekleme, 60 saniye metin çağrısı, 5 saniye kayıt. Daha kısa bir sınır, ücreti ödenmiş ve bitmek üzere olan bir üretimi keserdi. İptal sunucuya da ulaşır, Claude çağrısı durur. **Bedel:** Bağlantı sessizce ölürse pazarlamacı bunu 90 saniye sonra öğrenir. Backend süreleri uzarsa bu sayı da elle uzatılmalıdır.

**`content` gelmeden biten akış hatadır.** Taslaklar silinir, brief kalır, otomatik yeniden deneme yapılmaz; yeni istek ücretlidir, kararı pazarlamacı verir. **Bedel:** Bağlantı tam kayıttan sonra koparsa kampanya kaydedilmiş olur ama sayfa numarasını öğrenemez. Yeniden üretilince ikinci bir taslak oluşur; onaylanmayan taslak mesaj göndermez.

**Brief sekmede saklanır** (`sessionStorage`). Sayfa yenilenince durur, üretim başlamaz. **Alternatif:** `localStorage` kapanan sekmeden sonra da saklardı, ama brief ortak bir bilgisayarda kalırdı ve iki sekme birbirinin brief'ini ezerdi.

**Sayaç** backend gibi sayar: baştaki ve sondaki boşluklar hariç, Unicode karakteri olarak (emoji 1). Mesaj uzunlukları ise UTF-16 birimiyle sayılır (emoji 2); iki sayaç bilerek farklıdır.

**Adres:** `content` gelince `/campaigns/{id}` geçmişe eklenir, geri düğmesi brief'e döner.

**Ekran okuyucu:** Yalnızca aşamalar okunur (kitle seçiliyor, kişi sayısı, yeniden denemenin sebebi, hata). Akan metin okunan bölgenin dışındadır; bitince odak kampanya başlığına geçer. Başlık her zaman "Kampanya 12" yazar; yeni üretilen kampanyada başlığın görünmeyen açıklaması (`aria-describedby`) "Kaydedildi"dir ve odakla birlikte okunur. **Alternatif:** Bunu başlığa yazmak. Gönderimden sonra da orada kalırdı.

**Örnek cevaplar:** `web/src/testdata` içindeki dosyaları Go testleri gerçek cevapla karşılaştırır, sayfanın testleri aynı dosyaları okur. Bir olayın biçimi değişirse testler kalır. **Bedel:** Mock metni değişince bu dosyalar da güncellenir.

### Kampanya önizlemesi

**Tek kaynak API'dir.** Üretimden sonra da, yenilenince de, link açılınca da sayfa `GET /api/campaigns/{id}` cevabını gösterir. Üretimin son metni yalnızca bu cevap gelene kadar ve cevap alınamazsa ekrandadır.

**Üç örnek tek kutuda.** İsmi olan ilk alıcı, en uzun metin ve ismi olmayanlar, kutuların üstündeki seçimle aynı SMS ve email kutusunda gösterilir. **Neden:** Üç SMS'i alt alta göstermek, bir kişiye üç mesaj gidecekmiş gibi görünürdü. Etiket "En uzun isim" değil "En uzun metin"dir: kısa isimli bir kitlede en uzun metin "Değerli Müşterimiz" yazılan metindir.

**Seçim iki kanal için tektir.** **Neden:** Kanal başına seçim aynı üç seçeneği iki kez gösteriyordu. İsmi olmayan alıcı yalnızca bir kanalda olabilir; o zaman diğer kanal kendi son örneğini (ismi olmayanlar, o da yoksa en uzun metin) gösterir ve hangisini gösterdiğini yazar. **Bedel:** İki kanalda farklı örnekler aynı anda seçilemez.

**Alternatif:** Üç kutuyu birlikte göstermek. Hepsi bir bakışta görünürdü, ama dar ekranda altı kutu alt alta gelirdi.

**Bedel:** Diğer örnekleri görmek için seçim yapılır. En uzun uzunluk ve ismi olmayan kişi sayısı bu yüzden seçimden bağımsızdır; kutunun altında kapalı durur, basınca açılır. Sınırı aşan uzunluk kapalıyken de görünür.

**İlk örnek, kullanılabilir ismi olan ilk kişidir.** **Neden:** Kitlenin ilk kişisinin ismi yoksa ekran "Değerli Müşterimiz" ile açılıyor, isim yerleştirme bozuk sanılıyordu. Kimsenin ismi yoksa bu örnek hiç gelmez; kutu ismi olmayanların metniyle, metinde isim geçmiyorsa en uzun metinle açılır. **Bedel:** İlk örnek listenin gerçekten ilk kişisi olmayabilir, etiketi bu yüzden "İsmi olan ilk alıcı"dır.

**Bütün kullanıcıların seçildiği bir kez yazar.** API bunu `everyone` alanıyla bildirir, sayfa kitlenin yanında gösterir; `warnings` listesinde ayrıca yoktur. **Bedel:** API'yi doğrudan kullanan `everyone` alanına bakmalıdır.

**Seçimin yeri baştan ayrılır**, üretimden sonra önizleme yüklenince mesajları aşağı itmez. **Bedel:** Uyarı varsa mesajlardan önce geldiği için bir kez aşağı iter.

**Hatalar:**

| Durum | Görünen | Yeniden yükleme düğmesi |
|---|---|---|
| Kampanya yok (404) | Bu numarayla bir kampanya yok, silinmiş olabilir veya adres yanlıştır | Yok, sonuç değişmez |
| Numara rakam değil | Numara geçersiz; istek gönderilmez | Yok |
| Sunucu hatası | Sunucuda bir hata oluştu, HTTP kodu | Var |
| 10 saniye cevap yok | Sunucu 10 saniye içinde cevap vermedi | Var |
| Bağlantı yok veya cevap bozuk | Sunucudan cevap alınamadı | Var |

Üretimden hemen sonra düğme her hatada vardır ve son metin ekranda kalır; yalnızca kampanya silindiyse ikisi de kalkar. Sınır 10 saniyedir, çünkü bu istek Claude'u beklemez, yalnızca kitleyi okur.

**Geç gelen cevap:** Her kampanyanın ekranı ayrı kurulur. Başka kampanyaya geçilince eski ekran silinir, geç gelen cevabı yeni ekrana yazamaz.

**Yeniden yazmanın sebebi** sonuçta bir satır olarak kalır, çünkü `reset` cümlesi hızlı geçer ve okunamaz. Satır geçmiş zamandadır ("İlk metinde sorun vardı. … Metin bu yüzden bir kez yeniden yazıldı."), yoksa düzelmiş metinde sorun sürüyor gibi okunur. Bunun için `reset` olayında ayrı bir `note` vardır; modele giden ve eval raporuna yazılan `problem` şimdiki zamanda kalır. İkinci metinde de sorun varsa uyarı ayrıca görünür. İkinci deneme daha kötü olduğu için ilk metin tutulduysa satır yazılmaz. **Bedel:** Sebep kaydedilmez, sayfa yenilenince veya link başka sekmede açılınca görünmez.

### Dil ve paketler: TypeScript 6.0.3

**Neden:** API cevabının alanları tiplidir; yanlış yazılmış bir alan adı derlemede görülür. Tip kontrolü `make test` ile çalışır.

**Neden en yeni sürüm (7.1.2) değil:** `.vue` dosyalarını denetleyen `vue-tsc` 3.4.5 (en yeni sürüm) TypeScript 7 ile açılmıyor: kullandığı `typescript/lib/tsc` dosyası 7'de dışarıya kapalı (`ERR_PACKAGE_PATH_NOT_EXPORTED`). 26 Aralık 2026'da 7.1.2 ve 7.0.2 ile denendi, ikisi de aynı hatayı verdi. 6.0.3 yayındaki en yeni 6 sürümüdür ve şablondaki bilerek konmuş bir tip hatasını yakaladı.

**Alternatif:** JavaScript. İki paket daha az isterdi, alan adı hatasını yalnızca testler yakalardı.

Tarayıcıya giden tek paket Vue'dur. Router, durum yönetimi, CSS ve SSE kütüphanesi eklenmez: iki adres vardır ve akışı okumak kısa bir koddur. **Bedel:** Bunlar elle yazılır ve test edilir. Renkler, yazı boyutları ve boşluklar CSS değişkenleriyle tek dosyada tanımlanır.

### Metin düzenleme

**Metin kartın içinde yazılır.** SMS ve email kutusunun kendisi yazılabilir olur, ikinci bir önizleme yoktur; sayaç ve hata alanın altındadır. Kutu şablonu gösterir, isim yerleştirilmez. **Neden:** İsim yerleştirme kuralları sunucudadır; tarayıcıda ikinci kez yazılsaydı gidecek metinden farklı bir şey gösterebilirdi. Kayıttan sonra gerçek örnekler döner.

**Sınır aşımı** yazarken söylenir ama kaydı engellemez (karar 9). Ekran okuyucu sayacı her tuşta değil, yalnızca sınır geçildiğinde okur.

**Geçersiz alan:** Sunucunun hatası alanın altına yazılır, odak ilk hatalı alana gider, metin durur. Kurallar tarayıcıda tekrarlanmaz. **Bedel:** Hata ancak "Kaydet"e basınca görünür.

**Kaydın cevabı gelmezse** kayıt yapılmış olabilir. Sayfa 10 saniye bekler, sonra kampanyayı yeniden okur:

| Okunan | Görünen |
|---|---|
| Yeni versiyon, içeriği gönderilenle aynı | Kaydedilmiş sayılır |
| Versiyon değişmemiş | Kaydedilmemiş görünüyor, metin durur, yeniden denenebilir |
| Yeni versiyon, içeriği farklı | Aşağıdaki çakışma ekranı |
| Kampanya da okunamadı | Kaydedilip kaydedilmediği bilinmiyor, metin durur |

Aynı karşılaştırma `stale_version` cevabında da yapılır: ilk kayıt yazılmış, cevabı kaybolmuşsa ikinci basış çakışma gibi görünmez. **Alternatif:** Kaydı kendiliğinden yeniden göndermek. İlki yazıldıysa kendi versiyonuyla çakışırdı. **Bedel:** Başkası tam aynı metni kaydettiyse o da "kaydedildi" sayılır; içerik aynı olduğu için sonuç değişmez.

**Kaydedilmemiş değişiklik** varken "Brief'e dön", geri düğmesi, sekmeyi kapatmak ve yenilemek onay ister. Bu sırada biten bir üretim de sormadan yeni kampanyaya geçmez. Tarayıcı geri tuşunu engelletmez; adres değiştikten sonra sorulur, vazgeçilirse aynı adres geçmişe yeniden eklenir. **Bedel:** Vazgeçilince tarayıcının ileri geçmişi silinir. Yazılan metin saklanmaz, onaylanan çıkışta kaybolur.

### Kanal kutuları hemen kaydeder

Kutuya basmak yeni bir versiyon kaydeder, kanalın kişi sayısı kutunun yanında, gidecek mesaj sayısı onay düğmesinde güncellenir. Kayıt sürerken onay ve diğer kutu kapalıdır, kayıt başarısızsa kutu eski hâline döner. Son açık kanal kapatılamaz ve nedeni yazar. Metin düzenlenirken kutular kapalıdır. Kapalı kanalın metni salt okunur görünür, çünkü kaydedilemez; değiştirmek için önce kanal açılır.

Kampanya başka yerde değiştirildiyse kutunun isteği yeniden gönderilmez: son versiyon gösterilir, pazarlamacı kanalı yeniden seçer. Onaylanmış kampanyada kutular ve düzenleme yoktur.

**Alternatif:** Seçimi metinle birlikte "Kaydet" düğmesine bırakmak. Daha az versiyon yazardı, ama düğmenin yanındaki sayı kaydedilene kadar eski kalırdı.

**Bedel:** Her basış bir versiyon satırı ekler.

### Onayda ikinci soru yok

Mesaj sayısı düğmenin üstünde yazar, gönderimin geri alınamayacağı yanındadır.

**Alternatif:** Onay penceresi. Yanlış basışı azaltırdı, ama her onaya bir adım eklerdi ve düğmede yazandan yeni bir şey söylemezdi.

**Bedel:** Yanlış basış geri alınamaz.

### Silmede soru sorulur

"Kampanyayı sil" başlıkta "Düzenle"nin yanındadır ve tarayıcının onay penceresini açar; kaydedilmemiş değişiklikte de aynı pencere kullanılır. Onaylanamayan taslak da silinebilir. Metin düzenlenirken ve onaydan sonra düğme yoktur.

**Neden onayda soru yok da silmede var:** Onay düğmesinin üstünde mesaj sayısı, yanında geri alınamayacağı yazar. Silme düğmesi başlıkta, sık kullanılan "Düzenle"nin yanındadır ve sonucunu söyleyen bir not taşımaz.

| Silmenin cevabı | Görünen |
|---|---|
| Silindi | Brief sayfası |
| `stale_version` | Son versiyon, kampanyanın değiştiği ve silinmediği. Silme kendiliğinden yeniden gönderilmez, odak düğmeden başlığa geçer |
| `already_approved` | Onaylanan versiyon, gönderim durumu ve silinmediği |
| `not_found` | Kampanyanın silinmiş olduğu ve yeni kampanyaya nasıl geçileceği; metin ve düğmeler kalkar |
| 10 saniye cevap yok | Kampanya yeniden okunur: yoksa brief sayfası, duruyorsa yeniden deneme, daha yeni versiyonu varsa `stale_version` ile aynı bilgi, okunamazsa sonucun bilinmediği |

Silinmiş kampanyada onay ve kanal kutusu da aynı `not_found` ekranını açar. **Düzenlenen metin** ise ekranda kalır ve kopyalanması önerilir, çünkü başka yerde kaydı yoktur.

**Alternatif:** Kendi onay penceremiz. Görünüşü sayfaya uyardı, ama klavye odağı ve ekran okuyucu davranışı elle yazılırdı. **Bedel:** Pencerenin düğmeleri tarayıcının dilindedir.

### Onay düğmesi ne zaman kapalıdır

Onay engeli varken, metin düzenlenirken, kanal veya kitle kaydedilirken, kampanya silinirken ve çakışma ekranında onay verilemez. Düğme görünür kalır, nedeni altında yazar ve sayı göstermez, çünkü o sayıda mesaj gitmeyecektir. Klavyeyle ulaşılabilir, ekran okuyucu nedeni okur. Onay sürerken düzenleme ve kanal kutuları kapalıdır.

**Alternatif:** Düğmeyi gizlemek. Pazarlamacı neden onaylayamadığını anlamazdı.

### Onayın sonucu

Sayfa hiçbir durumda onayı kendiliğinden yeniden göndermez; pazarlamacı neyi onayladığını görmüş olmalıdır.

| Cevap | Görünen |
|---|---|
| Onaylandı | Onay zamanı ve kuyruğa yazılan mesaj sayısı cevaptan, ardından gönderim ekranı (karar 18). Bu sırada kampanya yeniden okunur; okunamazsa bilgiler ekranda kalır ve okunamadığı yazar |
| `stale_version` | Son versiyonun önizlemesi. Odak düğmeden başlığa geçer; düğmede kalsaydı ikinci Enter görülmemiş versiyonu onaylardı |
| `audience_changed` | Kaydedildiği andaki ve bugünkü kişi sayısı, "Kitleyi yenile" düğmesi. Düğme aynı metni yeni versiyon olarak kaydeder (karar 9); yeni önizleme gelene kadar onay kapalıdır |
| `not_approvable` | Sunucunun bildirdiği engeller |
| `already_approved` | Onaylanan versiyon |
| 10 saniye cevap yok | Kampanya yeniden okunur: onaylanmışsa sonuç, onaylanmamışsa yeniden deneme, okunamazsa sonucun bilinmediği |

Sonuç bilinmiyorken yeniden basmak güvenlidir: sunucu aynı versiyonun ikinci onayında ilk cevabı döner, mesajları yeniden yazmaz (karar 9).

**Alternatif:** Kitle değişince önizlemeyi kendiliğinden yenilemek. Bir basış eksik olurdu, ama değişiklik gözden kaçabilirdi.

**Bedel:** Kitlesi değişen kampanya için iki basış daha gerekir.

### Kayıtta `stale_version`

Pazarlamacının metni ve son versiyon yan yana gösterilir; hangisiyle devam edileceğini pazarlamacı seçer.

- **Benim metnimle devam et:** Metin düzenleme ekranında açılır, "Kaydet"e basınca son versiyonun üstüne yazılır.
- **Kanallar:** Son versiyonun kanal seçimi geçerli olur ve farklıysa bu ekranda yazar. Orada kapatılmış kanala yazılan metin kaydedilemez. Pazarlamacıda kapalı olup orada açılmış kanalın metni son versiyondan gelir.
- **Farklı alanlar:** İki metinde farklı olan alanın başlığında "farklı" yazar.
- **Eski kişi sayıları, uyarılar ve engeller** bu ekranda gizlenir, çünkü hepsi geçersiz kalan versiyona aittir.
- **`already_approved`:** Seçim sorulmaz, onaylanan versiyon gösterilir ve değişikliğin kaydedilmediği yazar.

**Alternatif:** Son versiyonu doğrudan yüklemek. Yazılan metin kaybolurdu.

**Bedel:** Ek bir ekran durumu. İki metin birleştirilmez.

### Kampanya listesi

Brief sayfası kampanyaları yeniden eskiye numarası, brief'inin başı ve durumuyla listeler (`GET /api/campaigns`, durumlar karar 18'de). En yeni 20'si gelir, daha eskileri düğmeyle 20'şer eklenir.

**Neden:** Adresi kaybeden, eski de olsa kampanyayı bulabilsin. **Alternatif:** Araması ve filtresi olan ayrı bir kampanya sayfası; case istemiyor. **Bedel:** Çok eski kampanyaya ulaşmak için düğmeye defalarca basılır.

- **Sayfa numarası yok:** Sonraki istek görülen son kampanyanın numarasını taşır (`?before=28`). Sayfa numarası olsaydı bu sırada eklenen veya silinen kampanya satırları kaydırır, biri tekrarlanır veya atlanırdı. Cevaptaki `more` daha eskisi olup olmadığını söyler; sorgu bunun için bir fazla kampanya okur.
- **Kayan kutu:** Liste uzasa da sayfa uzamaz, yaklaşık altı satır görünür. Kısa ekranda kutu ekranın en çok %70'idir, sayfayı kaydıracak yer kalır.
- **Odak:** Yeni satırlar gelince odak düğmeden ilk yeni satıra geçer. Düğmede kalsaydı klavye kullanan yeni satırları atlar, son sayfada düğmeyle birlikte odak da kaybolurdu. Kullanıcı bu sırada başka yere geçtiyse odak alınmaz.
- **Sonraki 20 okunamazsa** gelen satırlar kalır, düğmenin üstünde hata yazar ve düğme yeniden dener.

- **Okuma:** Sayfa açılınca ve kampanyadan dönünce okunur, kendiliğinden yenilenmez. **Bedel:** Açık kalan sayfada durum eskir; güncel durum kampanyanın kendi sayfasındadır. Kampanyadan dönünce liste yine ilk 20 ile başlar.
- **Yeri:** En alttadır, geç gelince hiçbir öğeyi kaydırmaz. Üretim sürerken hazır brief'ler gibi gizlenir.
- **Hata:** İlk 20 kampanya 5 saniyede gelmezse veya okunamazsa yerinde kısa bir hata yazar, brief formu çalışır.
- **Brief** en fazla 200 karakterdir, satıra sığmayan kısmı görünmez. Tamamı konsaydı ekran okuyucu her satırda 2.000 karaktere kadar okurdu.
- **Onaylanamayan taslak** da "Onay bekliyor" görünür. Ayırmak için her taslağın kitlesini yeniden hesaplamak gerekirdi; engel kampanya sayfasında yazar.

### Gerçek tarayıcı testi yok

Bileşenler `make test` içinde sahte bir tarayıcı ortamında (jsdom) sınanır; görünüm, dar ekran ve klavye elle denenir.

**Alternatif:** Playwright. Gerçek düzeni ve klavyeyi sınardı, ama imajı sıkıştırılmış hâliyle yaklaşık 1 GB'tır (v1.66.1) ve testleri uzatırdı. Brief'ten gönderimin bitişine kadar olan yolu Go testi tarayıcısız geçer (karar 18).

**Bedel:** Görünüm, klavye kullanımı veya sayfa ile API'nin gerçek tarayıcıda birlikte çalışması bozulursa `make test` bunu yakalamaz.

## 18. Gönderim durumu

`GET /api/campaigns/{id}/status` kampanyanın kanal başına mesaj sayılarını ve duraklamayı döner.

### Hangi mesaj hangi sayıda

| Alan | `messages` satırı |
|---|---|
| `waiting` | `pending` ve `claim_no = 0` |
| `sending` | `sending` |
| `retrying` | `pending` ve `claim_no > 0` |
| `sent`, `failed`, `uncertain`, `skipped` | Aynı adlı durum |

**Neden `attempts` değil `claim_no`:** 429 ve kurulamayan bağlantı deneme hakkını geri verir (karar 8). O mesaj denendiği hâlde `attempts` 0 kalır ve hiç denenmemiş gibi görünürdü. `claim_no` her almada artar, geri alınmaz. **Bedel:** İstek çıkmadan kuyruğa dönen mesaj da, örneğin worker kapanırken, `retrying` sayılır.

**`skipped` ayrı sayılır.** Sayılmasaydı toplam `total`'i tutmazdı ve gönderim eksik bitmiş görünürdü.

**Bitiş** ayrı bir alanda tutulmaz, `waiting`, `sending` ve `retrying` sıfırsa kampanya bitmiştir. **Alternatif:** `campaigns` tablosunda bir bitiş zamanı. Son mesajı kapatan worker'ın onu da yazması gerekirdi ve iki kayıt birbirinden ayrılabilirdi.

**Kapalı kanal cevapta yoktur**, çünkü mesajı yoktur. **Alternatif:** Sıfırlarla döndürmek; hiç gönderilmeyen kanal bitmiş gibi görünürdü.

### Duraklama

`paused_seconds` `channels.paused_until` değerinden, veritabanının saatiyle hesaplanır; tarih değil kalan saniye döner. **Neden:** Bu değeri de aynı saat yazar. Tarayıcının saati yanlışsa tarihten hesaplanan süre yanlış çıkardı. Süre yukarı yuvarlanır, geçince `null` olur.

Duraklama kampanyanın değil kanalındır, o kanaldan gönderen bütün kampanyalarda aynı görünür. **Bedel:** Veritabanının saati duraklama sırasında ileri atlarsa cevap `null` olur ama worker kendi saatiyle durmayı sürdürür (karar 8); 429 veritabanına yazılamadıysa duraklama hiç görünmez.

### Gönderim ekranı

Onaydan sonra panelde onay kutusunun yerini alır; bitmiş kampanyanın linki açılınca da aynı ekran gelir.

| Etiket | Ne zaman |
|---|---|
| Sırada | Hiçbir kanalda alınmış mesaj yok |
| Gönderiliyor | En az bir mesaj alındı, bitmedi |
| Gönderildi | Bitti ve bütün mesajlar gönderildi |
| Bitti | Bitti; başarısız, belirsiz veya izni geri çekilen mesaj var. Sayısı panel başlığında yazar |

**Neden "Sırada" ayrı:** Worker mesajları onay sırasıyla alır. 4.551 mesajlık bir kampanyanın hemen ardından onaylanan ikincisi 28 saniye 0'da kaldı; "Gönderiliyor" yazsaydı takılmış görünürdü. Altındaki not "Varsa önceki mesajlar bitince başlar" der. **Bedel:** Önünde kampanya olmasa da onaydan sonra yaklaşık 1 saniye "Sırada" görünür. Worker çalışmıyorsa da "Sırada" yazar, sayfa ikisini ayıramaz.

**"Bekleyen" sayısı yoldaki mesajı da içerir.** Ayrı satır her saniye 0 ile birkaç mesaj arasında gidip gelirdi.

**Kanalın altındaki satır** yalnızca bir süre bekleniyorsa yazar: kanal duruyorsa ne zaman devam edeceği, yalnızca tekrar bekleyen mesaj kaldıysa ne zaman deneneceği. Kanal dururken tekrar süresi yazmaz, çünkü o mesaj da kanalın açılmasını bekler. Bu kampanyada işi biten kanalın duraklaması yazmaz. 60 saniye ve üstü en yakın dakikaya yuvarlanıp "yaklaşık 6 dk sonra" diye yazar. Satırın yeri boşken de ayrılır, sayılar yer değiştirmez. **Bedel:** Çoğu zaman orada boşluk görünür. İzni geri çekilen satırı yalnızca varsa çıkar ve çıktığında altındakileri bir satır iter.

**Dar ekranda** panel mesajların üstüne çıkar, onaydan sonra bakılan şey odur. **Bedel:** Ekran okuyucu paneli yine mesajlardan sonra okur; onaydan sonra odak zaten paneldedir.

### Listedeki durum

`GET /api/campaigns` her kampanyaya `draft`, `queued`, `sending` veya `finished` der. `queued` ekrandaki "Sırada" ile aynı kuraldır: kampanyanın bütün mesajları `waiting`'dir. Kural SQL'de ve sayfada ayrı yazılıdır; bir test iki sonucu aynı mesajlar için karşılaştırır.

**Alternatif:** Durumu `campaigns` tablosunda tutmak. Worker'ın her değişikliği oraya da yazması gerekirdi ve iki kayıt birbirinden ayrılabilirdi.

### Yenileme: SSE değil, saniyede bir istek

Sonraki istek cevap geldikten 1 saniye sonra çıkar, aynı anda tek istek olur.

**Alternatif:** SSE. Gönderim ayrı bir süreçte olduğu için API yine veritabanına sormak zorundaydı; ayrıca yeniden bağlanma ve kapanırken açık akışları kesme gerekirdi. **Bedel:** Açık her sekme saniyede bir sorgu demektir ve sayılar yaklaşık 1 saniye geriden gelir.

- **Süre sınırı:** İstek 5 saniyede cevap almazsa bırakılır ve kopma sayılır.
- **Kopma:** Son sayılar ve etiket kalır, "Güncellenemiyor, son bilgi 20:22:31" yazar. Aralık 2, 5, sonra 10 saniyedir. Kalan süreler gizlenir, eski bir geri sayım yanlış olurdu. **Bedel:** Bağlantı geldikten sonra ekran en çok 10 saniye eski kalabilir.
- **Durma:** Sekme arka plandayken, gönderim bitince ve sayfadan çıkınca istek atılmaz, yoldaki istek kesilir. Sekmeye dönünce hemen sorulur. Arka plan sekmesinde etiket eski kalır.
- **Ekran okuyucu:** Yalnızca başlangıç, bitiş ve bağlantının kopup gelmesi duyurulur. Duraklama duyurulmaz: 4.551 mesajlık denemede yalnızca SMS kanalı en az 10 kez, en çok 4 saniye durdu. İlerleme çubuğu kanalın adını ve "1.401 / 2.197 gönderildi" değerini taşır.

### Yeni indeks yok

Sorgu `messages_once_per_user_and_channel` indeksiyle kampanyanın mesajlarını bulur ve sayar. **Ölçüldü** (27 Aralık 2026, PostgreSQL 17.12, 568.000 mesaj, veri bellekte):

| | Bugünkü şema | `(campaign_id, channel, status)` ve sorgunun okuduğu diğer sütunlar |
|---|---|---|
| 4.600 mesajlık kampanya | 4,7 ms | 2,4 ms |
| 200.000 mesajlık kampanya | 119 ms | 80 ms |
| 100 mesajı alıp geri koymak | 8 ms | 34 ms |

Kampanya listesi de aynı indeksi kullanır. **Ölçüldü** (28 Aralık 2026, aynı sürüm, 1,2 milyon mesaj, veri bellekte): 20 kampanyalık sayfada her kampanyada 4.600 mesaj varken 64 ms, birinde 200.000 mesaj varken 116 ms. Liste 5 kampanyayken aynı ölçüm 13 ve 67 ms idi.

**Neden:** Seed verisinin boyutunda indeks yaklaşık 2 ms kazandırır, her mesajın durum değişikliğini ise pahalılaştırır. Yazma ölçümü aynı satırları tekrar tekrar değiştirdi, gerçek fark daha küçük olabilir.

**Bedel:** Süre kampanyanın mesaj sayısıyla büyür. Yüz binlerce mesajlık kampanyalarda sayaçları ayrı tutmak gerekir.

### Uçtan uca test

`cmd/api/flow_test.go` brief'ten gönderimin bitişine kadar bütün yolu gerçek adreslerden, gerçek worker koduyla ve PostgreSQL ile geçer; yalnızca LLM ve provider sahtedir. Provider bilerek 429, 500 ve 400 döner, bir mesajı kabul edip bağlantıyı koparır.

**Test süre beklemez.** Sorunlar test onları kaldırana kadar sürer, durum ancak değişmez hâle gelince denetlenir; artan bekleme veritabanında öne alınır. **Neden:** "2 saniyelik duraklamayı yakala" gibi bir denetim yavaş bilgisayarda kaçırılırdı. Beklemelerin kendisini worker'ın testleri denetler. **Ölçüldü:** 735 mesajla yaklaşık 8 saniye, işlemcinin yarısı verildiğinde 8,3 saniye.

**Bedel:** Worker testte ayrı süreç değildir, compose ayarları ve sayfa bu testin dışındadır.

## 19. Metrikler

`GET /metrics` API'de ve worker'da vardır. Metriklerin anlamı README'dedir.

### Neden bu metrikler

Mesaj ve duraklama sayıları veritabanından okunur, çünkü bütün worker'lar için doğru olan tek yer orasıdır. LLM denemeleri, tokenlar ve gönderim denemeleri veritabanında tutulmaz, bu yüzden bellekte sayılır.

**Bedel:** Bellekteki sayaçlar yeniden başlayınca sıfırlanır. Prometheus `rate()` ile bunu telafi eder, elle okuyan kişi bilmelidir.

### Nerede sayılır

- **LLM denemesi:** `attempt` içinde, çıktı doğrulandıktan sonra ve iptal denetiminden önce, her denemede bir kez. Böylece kurallara uymayan çıktı `ok` sayılmaz, sayfa veya sunucu kapanınca yarıda kalan deneme de sayılır.
- **Token:** Claude istemcisinde, hata denetiminden önce. Hata veren ve yarıda kopan çağrının o ana kadar bildirilen tokenları da sayılır. **Bedel:** Claude çıktı toplamını yanıtın sonunda bildirir; çağrı ondan önce koparsa sayaç faturadan düşük kalır.
- **Gönderim:** Worker'da, sonuç veritabanına yazılmadan önce. Veritabanı o anda kapalıysa da deneme sayılır.

### Etiketler sabit listeden

Bütün etiket değerleri kodda yazılıdır ve hepsi 0 olsa da cevapta yer alır. Listede olmayan bir değer sayılmaz, loga yalnızca metriğin adı yazılır.

**Neden:** Brief, adres veya hata metni metriğe sızamaz ve cevabın boyutu değişmez. Baştan 0 yazılan sayaçta ilk hata da artış olarak görünür. Mesaj durumlarının ve kanalların şemayla aynı olduğunu bir test denetler.

### Paket yok

**Alternatif:** `prometheus/client_golang`. Beş metrik için birkaç paket birden getirirdi; gereken biçim metrik başına iki açıklama satırı ve sayılardır. **Bedel:** Süre dağılımı (histogram) gerekirse paket eklemek daha doğru olur. Biçim `promtool check metrics` (Prometheus 3.5.0) ile bir kez elle denetlendi, `make test` bunu yapmaz.

### Veritabanı okunamazsa 503

LLM sayaçları bellekte olsa da yazılmaz. **Neden:** Eksik bir cevap tam sanılabilir, okunamayan mesaj sayısı 0 gibi görünebilirdi. **Bedel:** Veritabanı kapalıyken LLM sayaçları da okunamaz. Süre sınırı 5 saniyedir, Prometheus'un varsayılan 10 saniyesinden kısadır.

### Mesaj sayımı için yeni indeks yok

Sorgu bütün `messages` tablosunu okur. **Ölçüldü** (27 Aralık 2026, PostgreSQL 17.12, 1,2 milyon mesaj, 387 MB tablo, veri bellekte):

| | Süre |
|---|---|
| Bugünkü şema (PostgreSQL iki yardımcı süreç kullanır) | 107 ms |
| Yardımcı süreç olmadan | 251 ms |
| `(channel, status)` indeksiyle | 61 ms |

**Neden:** 15 saniyede bir okunan bir sayı için 107 ms yeterlidir; indeks ise her durum değişikliğinde yazmayı pahalılaştırırdı. **Bedel:** Süre bütün kampanyaların toplam mesajıyla büyür. Veri diskten okunurken ölçülmedi.

### Worker'ın adresi dışarı açılmaz

Birden fazla worker aynı portu bilgisayara açamaz, okumak için de gerekmez.

### Karşılaştırma

3.350 mesajlık bir kampanya mock LLM ve mock provider'ın varsayılan hata oranlarıyla bitirildi (27 Aralık 2026):

| | SMS | Email |
|---|---|---|
| `campaign_messages`, `sent` | 1.621 | 1.729 |
| Veritabanında `sent`, provider'da `accepted` | 1.621 | 1.729 |
| Worker: `sent` + `unknown` + `throttled` | 1.621 + 77 + 7 = 1.705 | 1.729 + 99 + 9 = 1.837 |
| Provider'da `received` | 1.705 | 1.837 |

Fark çıkmadı. Şu durumlarda çıkar: `unreachable` ve `unsent` provider'a hiç ulaşmaz; provider veya worker yeniden başlarsa kendi sayacı sıfırlanır; öldürülen worker'ın yoldaki istekleri yalnızca provider'da sayılır.
