# Eval raporu

| | |
|---|---|
| Tarih | 2026-12-27 20:58:09 UTC |
| Durum | tamamlandı |
| Model | claude-haiku-5-5 |
| Effort | kitle high, metin medium |
| Prompt ve şema özeti | kitle `e38dd6ec1058`, metin `61a7604f75fc` |
| Veri | sabit seed, sürelerin sayıldığı an 2026-01-15 12:00 UTC |
| Brief ve deneme | 5 brief, her biri 3 kez |
| Claude çağrısı | 30 |
| Süre | 130.1 sn |
| Token, kitle | 49443 girdi, 5917 çıktı |
| Token, metin | 26883 girdi, 19214 çıktı |
| Maliyet | $0.0202, sınır $0.250 |

## Özet

| Çalışması gereken brief | Sonuç |
|---|---|
| Doğru kitle | 15/15 |
| Yanlış kitle | 0 |
| Gereksiz durdu | 0 |
| Hata | 0 |
| Gereksiz uyarı | 1/15 |

| Durması gereken brief | Sonuç |
|---|---|
| Durdu, tür doğru | 0/0 |
| Durdu, tür yanlış | 0 |
| Durmadı | 0 |
| Hata | 0 |

| Metinler | Sonuç |
|---|---|
| Metin üretildi | 15/15 |
| Brief'teki oran ve bağlantı SMS'te ve email'de var | 12/12 |
| Brief'te olmayan oran veya bağlantı, ilk çıktılar dahil | 0 |
| Brief'te olmayan oran veya bağlantı, gösterilen metinde | 0 |
| SMS sınırı aşıldı, ilk çıktılar dahil | 0 |
| SMS sınırı aşıldı, gösterilen metinde | 0 |
| İkinci deneme, kitle | 0 |
| İkinci deneme, metin | 0 |

## Brief'ler

Eksik ve fazla, her denemede beklenene göre kişi sayısıdır.

| Brief | Beklenen | Doğru | Eksik | Fazla | Uyarı | İkinci deneme | Süre | Token | Maliyet |
|---|---|---|---|---|---|---|---|---|---|
| case | Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar (456 kişi) | 3/3 | 0, 0, 0 | 0, 0, 0 | 0 | 0 | 27.4 sn | 15390 + 5426 | $0.0043 |
| iki-hafta | Son 14 günde alışveriş yapan kullanıcılar (333 kişi) | 3/3 | 0, 0, 0 | 0, 0, 0 | 0 | 0 | 18.1 sn | 15114 + 3340 | $0.0032 |
| kirk-bes-gun | Son 45 günde alışveriş yapmayan kullanıcılar (2096 kişi) | 3/3 | 0, 0, 0 | 0, 0, 0 | 0 | 0 | 28.0 sn | 15180 + 5623 | $0.0043 |
| uc-kosul | Şehri Ankara olan, son 90 günde alışveriş yapmayan ve en az bir alışverişi olup toplam harcaması en az 1.500 TL olan kullanıcılar (26 kişi) | 3/3 | 0, 0, 0 | 0, 0, 0 | 1 | 0 | 26.7 sn | 15360 + 5288 | $0.0042 |
| metin-istegi | Şehri Gaziantep olan kullanıcılar (184 kişi) | 3/3 | 0, 0, 0 | 0, 0, 0 | 0 | 0 | 29.9 sn | 15282 + 5454 | $0.0043 |

## Denemeler

Hitap, üslup ve anlam kodla ölçülmez; metinleri okuyarak değerlendir.

### case

```text
Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.
```

Beklenen: Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 10.4 sn, 5130 girdi + 1928 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, sepetinde kalan ürünler için %30 indirim hatırlatması. Sepetine göz atabilirsin.

Konu: Sepetindeki ürünler için %30 indirim

Merhaba {{first_name}},

Sepetinde bıraktığın ürünler için %30 indirim hatırlatması yapmak istedik.

Sepetine dönüp göz atabilirsin.

İyi günler dileriz.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.3 sn, 5130 girdi + 1697 çıktı token, $0.0014

```text
SMS: {{first_name}}, sepetinde kalan ürünler için %30 indirim var. Sepetine göz atmak ister misin?

Konu: Sepetindeki ürünler için %30 indirim

Merhaba {{first_name}},

Sepetinde seçtiğin ürünler için %30 indirim var.

Sepetine dönüp ürünlere tekrar göz atabilirsin.

İyi alışverişler dileriz.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.7 sn, 5130 girdi + 1801 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, sepetinde bıraktığın ürünlerde %30 indirim var. Sepetine göz atmak ister misin?

Konu: {{first_name}}, sepetindeki ürünlerde %30 indirim

Merhaba {{first_name}},

Sepetinde bıraktığın ürünler için sana %30 indirim hazırladık. Sepetine göz atmak ister misin?

Sevgiler
```

### iki-hafta

```text
Son iki haftada alışveriş yapan müşterilere teşekkür et.
```

Beklenen: Son 14 günde alışveriş yapan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Son 14 günde alışveriş yapan kullanıcılar (eksik 0, fazla 0 kişi)
- 5.6 sn, 5038 girdi + 1035 çıktı token, $0.0010

```text
SMS: Merhaba {{first_name}}, bizi tercih ettiğiniz için teşekkür ederiz. Desteğiniz bizim için çok değerli.

Konu: Bizi tercih ettiğiniz için teşekkür ederiz

Merhaba {{first_name}},

Bizi tercih ettiğiniz için teşekkür ederiz. Desteğiniz bizim için çok değerli.

İyi günler dileriz.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Son 14 günde alışveriş yapan kullanıcılar (eksik 0, fazla 0 kişi)
- 6.1 sn, 5038 girdi + 1172 çıktı token, $0.0011

```text
SMS: Merhaba {{first_name}}, alışverişiniz için teşekkür ederiz. Desteğiniz bizim için çok değerli.

Konu: Alışverişiniz için teşekkür ederiz

Merhaba {{first_name}},

Alışverişiniz için teşekkür ederiz. Desteğiniz bizim için çok değerli.

İyi günler dileriz.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Son 14 günde alışveriş yapan kullanıcılar (eksik 0, fazla 0 kişi)
- 6.5 sn, 5038 girdi + 1133 çıktı token, $0.0011

```text
SMS: Merhaba {{first_name}}, alışverişleriniz için teşekkür ederiz. Bizi tercih ettiğiniz için minnettarız.

Konu: {{first_name}}, alışverişiniz için teşekkür ederiz

Merhaba {{first_name}},

Alışverişleriniz için teşekkür ederiz. Bizi tercih etmeniz bizim için çok değerli.

Sizinle çalışmaktan memnuniyet duyuyoruz. İyi günler dileriz.
```

### kirk-bes-gun

```text
Son 45 gündür alışveriş yapmayanlara %25 indirimle kendimizi hatırlat.
```

Beklenen: Son 45 günde alışveriş yapmayan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Son 45 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.7 sn, 5060 girdi + 1851 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, size %25 indirim fırsatıyla kendimizi hatırlatmak istedik.

Konu: %25 indirimle kendimizi hatırlatıyoruz

Merhaba {{first_name}},

Kendimizi hatırlatmak istedik. Sizin için %25 indirim hazırladık.

Saygılarımızla
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Son 45 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.7 sn, 5060 girdi + 1713 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, %25 indirimli teklifimizi hatırlatmak istedik.

Konu: %25 indirimli teklifimiz hakkında kısa bir hatırlatma

Merhaba {{first_name}},

%25 indirimli teklifimizi hatırlatmak istedik. Teklifimizle ilgili sorularınız olursa bize ulaşabilirsiniz.

İyi günler dileriz.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Son 45 günde alışveriş yapmayan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.6 sn, 5060 girdi + 2059 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, size özel %25 indirim fırsatımızı hatırlatmak istedik.

Konu: %25 indirim fırsatını hatırlatmak istedik

Merhaba {{first_name}},

%25 indirim fırsatımızı sizinle paylaşmak istedik. Bu teklif ile %25 indirimden yararlanabilirsiniz.

Saygılarımızla
```

### uc-kosul

```text
Ankara'da toplam 1.500 TL'den fazla harcamış ama son 90 gündür alışveriş yapmayan müşterilere %30 indirimle geri dön çağrısı yap.
```

Beklenen: Şehri Ankara olan, son 90 günde alışveriş yapmayan ve en az bir alışverişi olup toplam harcaması en az 1.500 TL olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Şehri Ankara olan, son 90 günde alışveriş yapmayan ve en az bir alışverişi olup toplam harcaması en az 1.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.2 sn, 5120 girdi + 1887 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, %30 indirim fırsatı için bize geri dönün.

Konu: %30 indirim fırsatı için bize geri dönün

Merhaba {{first_name}},

%30 indirim fırsatı için bize geri dönebilirsiniz.

İyi alışverişler dileriz.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Şehri Ankara olan, son 90 günde alışveriş yapmayan ve en az bir alışverişi olup toplam harcaması en az 1.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.1 sn, 5120 girdi + 1763 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, %30 indirim teklifimizi sizin için hazırladık. Detaylar için bizi takip edin.

Konu: %30 indirim teklifimiz sizin için hazır

Merhaba {{first_name}},

%30 indirim teklifimizi sizin için hazırladık.

Detaylar için bizi takip etmeye devam edin.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Şehri Ankara olan, son 90 günde alışveriş yapmayan ve en az bir alışverişi olup toplam harcaması en az 1.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, %30 indirimle geri dön çağrısı yap
- 8.4 sn, 5120 girdi + 1638 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, %30 indirim fırsatı sizin için hazır.

Konu: %30 indirim fırsatı sizin için hazır

Merhaba {{first_name}},

%30 indirim fırsatı sizin için hazır. Alışverişlerinizde bu teklifi değerlendirebilirsiniz.

İyi günler dileriz.
```

### metin-istegi

```text
Gaziantep'teki kullanıcılara %15 indirimi duyur. Esprili bir dil kullan, emoji koyma, tek cümle yaz.
```

Beklenen: Şehri Gaziantep olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Şehri Gaziantep olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.3 sn, 5094 girdi + 1555 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, %15 indirim seni bulmak için yola çıktı, cüzdanın da bunu fark edecek.

Konu: Sana özel %15 indirim, cüzdanın haberi olsun

Merhaba {{first_name}}, %15 indirim seni bulmak için yola çıktı, cüzdanın da bunu fark edecek.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Şehri Gaziantep olan kullanıcılar (eksik 0, fazla 0 kişi)
- 11.4 sn, 5094 girdi + 2091 çıktı token, $0.0016

```text
SMS: Merhaba {{first_name}}, bu sefer indirim konuşuyor: %15 indirim senin için hazır, sürpriz yok, sadece tasarruf var.

Konu: Bu sefer indirim konuşuyor: %15

Merhaba {{first_name}}, bu sefer indirim konuşuyor ve lafı uzatmadan söylüyoruz: %15 indirim senin için hazır.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Şehri Gaziantep olan kullanıcılar (eksik 0, fazla 0 kişi)
- 10.1 sn, 5094 girdi + 1808 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, Gaziantep'te %15 indirim var, gözün kapalı gelsen de kaçırma!

Konu: Gaziantep'te %15 indirim, şakası yok!

Merhaba {{first_name}}, Gaziantep'te %15 indirimle cüzdanına biraz nefes aldırmanın tam zamanı, şaka değil!
```
