# Eval raporu

| | |
|---|---|
| Tarih | 2026-12-27 22:24:33 UTC |
| Durum | tamamlandı |
| Model | claude-haiku-5-5 |
| Effort | kitle high, metin medium |
| Prompt ve şema özeti | kitle `e38dd6ec1058`, metin `cab5c8876bfc` |
| Veri | sabit seed, sürelerin sayıldığı an 2026-01-15 12:00 UTC |
| Brief ve deneme | 4 brief, her biri 10 kez |
| Claude çağrısı | 77 |
| Süre | 338.3 sn |
| Token, kitle | 131750 girdi, 26180 çıktı |
| Token, metin | 76286 girdi, 41785 çıktı |
| Maliyet | $0.0548, sınır $0.250 |

## Özet

| Çalışması gereken brief | Sonuç |
|---|---|
| Doğru kitle | 37/40 |
| Yanlış kitle | 0 |
| Gereksiz durdu | 3 |
| Hata | 0 |
| Gereksiz uyarı | 7/37 |

| Durması gereken brief | Sonuç |
|---|---|
| Durdu, tür doğru | 0/0 |
| Durdu, tür yanlış | 0 |
| Durmadı | 0 |
| Hata | 0 |

| Metinler | Sonuç |
|---|---|
| Metin üretildi | 37/37 |
| Brief'teki oran ve bağlantı SMS'te ve email'de var | 17/17 |
| Brief'te olmayan oran veya bağlantı, ilk çıktılar dahil | 0 |
| Brief'te olmayan oran veya bağlantı, gösterilen metinde | 0 |
| Kitle tutarı yazıldı, ilk çıktıda | 0/20 |
| Kitle tutarı yazıldı, gösterilen metinde | 0/20 |
| Teklif tutarı SMS'te veya email'de eksik | 0/17 |
| SMS sınırı aşıldı, ilk çıktılar dahil | 0 |
| SMS sınırı aşıldı, gösterilen metinde | 0 |
| İkinci deneme, kitle | 0 |
| İkinci deneme, metin | 0 |

## Brief'ler

Eksik ve fazla, her denemede beklenene göre kişi sayısıdır.

| Brief | Beklenen | Doğru | Eksik | Fazla | Uyarı | İkinci deneme | Süre | Token | Maliyet |
|---|---|---|---|---|---|---|---|---|---|
| harcama-ve-indirim | En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (290 kişi) | 10/10 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 1 | 0 | 85.7 sn | 53540 + 16821 | $0.0138 |
| ayni-tutar | En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar (579 kişi) | 7/10 | 0, 0, -, 0, 0, -, 0, 0, -, 0 | 0, 0, -, 0, 0, -, 0, 0, -, 0 | 0 | 0 | 93.5 sn | 47586 + 19274 | $0.0144 |
| farkli-tutar | En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (717 kişi) | 10/10 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 5 | 0 | 81.0 sn | 53720 + 16986 | $0.0139 |
| kanal-istegi | Şehri İzmir olan kullanıcılar (196 kişi) | 10/10 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 0, 0, 0, 0, 0, 0, 0, 0, 0, 0 | 1 | 0 | 78.1 sn | 53190 + 14884 | $0.0128 |

## Denemeler

Hitap, üslup ve anlam kodla ölçülmez; metinleri okuyarak değerlendir.

### harcama-ve-indirim

```text
Toplam 4.000 TL ve üzeri harcayanlara %40 indirimi kısa ve resmi bir dille bildir.
```

Beklenen: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.6 sn, 5354 girdi + 1734 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, size %40 indirim fırsatımızı sunuyoruz.

Konu: %40 indirim fırsatı

Merhaba {{first_name}},

%40 indirim fırsatını sizin için hazırladık.

Saygılarımızla
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.8 sn, 5354 girdi + 1508 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, size özel %40 indirim fırsatını sunuyoruz. Bu fırsattan yararlanmanızı rica ederiz.

Konu: %40 indirim fırsatı

Merhaba {{first_name}},

Size özel %40 indirim fırsatını duyurmaktan memnuniyet duyarız.

Fırsattan yararlanmanızı rica ederiz.

Saygılarımızla
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.2 sn, 5354 girdi + 1338 çıktı token, $0.0012

```text
SMS: Sayın {{first_name}}, %40 indirim fırsatını size sunuyoruz. Saygılarımızla.

Konu: Size özel %40 indirim fırsatı

Sayın {{first_name}},

Size özel %40 indirim fırsatını sunmaktan memnuniyet duyuyoruz.

Saygılarımızla.
```

**Deneme 4: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.2 sn, 5354 girdi + 1856 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, size özel %40 indirim fırsatı tanımlanmıştır.

Konu: Size özel %40 indirim fırsatı

Merhaba {{first_name}},

Size özel %40 indirim fırsatını bilgilerinize sunarız. Bu indirimden faydalanmanızı rica ederiz.

Saygılarımızla
```

**Deneme 5: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, %40 indirimi kısa ve resmi bir dille bildir
- 8.6 sn, 5354 girdi + 1783 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, %40 indirim fırsatı sizin için tanımlanmıştır. Saygılarımızla

Konu: Size Özel %40 İndirim Fırsatı

Merhaba {{first_name}},

%40 indirim fırsatı sizin için tanımlanmıştır.

Bilgilerinize sunarız.

Saygılarımızla
```

**Deneme 6: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.2 sn, 5354 girdi + 1943 çıktı token, $0.0015

```text
SMS: Sayın {{first_name}}, %40 indirimden yararlanabilirsiniz.

Konu: %40 indirim fırsatı

Sayın {{first_name}},

Sizin için %40 indirim fırsatı hazırladık. Bu fırsattan yararlanmanızı rica ederiz.

Saygılarımızla
```

**Deneme 7: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.8 sn, 5354 girdi + 1735 çıktı token, $0.0014

```text
SMS: Sayın {{first_name}}, %40 indirim teklifimiz başladı. Teklif kapsamında indirimden yararlanabilirsiniz.

Konu: %40 indirim teklifimiz başladı

Sayın {{first_name}},

%40 indirim teklifimiz başladı. Teklif kapsamında indirim uygulanır.

Saygılarımızla.
```

**Deneme 8: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.0 sn, 5354 girdi + 1750 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, size özel %40 indirim fırsatını sunuyoruz.

Konu: Size Özel %40 İndirim Fırsatı

Merhaba {{first_name}},

Size özel %40 indirim fırsatını sunmaktan memnuniyet duyarız. Bu fırsattan yararlanmanızı rica ederiz.

Saygılarımızla
```

**Deneme 9: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.2 sn, 5354 girdi + 1585 çıktı token, $0.0013

```text
SMS: Sayın {{first_name}}, %40 indirim fırsatını sizinle paylaşmak isteriz.

Konu: %40 indirim fırsatı

Sayın {{first_name}},

%40 indirim fırsatını sizinle paylaşmak isteriz.

Saygılarımızla.
```

**Deneme 10: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 4.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.1 sn, 5354 girdi + 1589 çıktı token, $0.0013

```text
SMS: Sayın {{first_name}}, size %40 indirim tanımlanmıştır. Kampanyamız başlamıştır. Saygılarımızla

Konu: Size Özel %40 İndirim Kampanyamız Başladı

Sayın {{first_name}},

Size %40 indirim tanımlanmıştır. Kampanyamız başlamıştır.

Saygılarımızla
```

### ayni-tutar

```text
Toplam harcaması 3.000 TL'yi geçenlere, 3.000 TL ve üzeri alışverişlerinde geçerli %10 indirimi duyur.
```

Beklenen: En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.2 sn, 5382 girdi + 1930 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı.

Konu: 3.000 TL ve üzeri alışverişlerde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirimi sizin için hazırladık.

İndirimden faydalanmak için alışverişinizi 3.000 TL ve üzeri tutarda yapmanız yeterli.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 11.1 sn, 5382 girdi + 2394 çıktı token, $0.0017

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı.

Konu: 3.000 TL ve üzeri alışverişlerinizde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı.

İyi alışverişler dileriz.
```

**Deneme 3: gereksiz durdu**

- Desteklenmeyen istek: `audience`, 3.000 TL ve üzeri alışverişlerinde geçerli %10 indirimi
- Hata: Bu istekler desteklenmiyor: 3.000 TL ve üzeri alışverişlerinde geçerli %10 indirimi. Brief'i düzenleyip yeniden deneyin. Kullanılabilen kitle koşulları: şehir, sepete ekleme, alışveriş ve toplam harcama. Bölge yerine şehirleri tek tek yazabilirsiniz.
- 4.8 sn, 3304 girdi + 952 çıktı token, $0.0008

**Deneme 4: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.001 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 11.9 sn, 5382 girdi + 2358 çıktı token, $0.0017

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı sizi bekliyor.

Konu: 3.000 TL ve üzeri alışverişlerde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirimden yararlanabilirsiniz.

Fırsatı kaçırmamanız için size özel bu indirimi paylaşmak istedik.
```

**Deneme 5: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.001 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 10.7 sn, 5382 girdi + 2151 çıktı token, $0.0016

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı.

Konu: 3.000 TL ve üzeri alışverişlerde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatını kaçırmayın.

3.000 TL ve üzeri alışverişlerinizde %10 indirimle alışverişinizi yapabilirsiniz.
```

**Deneme 6: gereksiz durdu**

- Desteklenmeyen istek: `audience`, 3.000 TL ve üzeri alışverişlerinde geçerli
- Hata: Bu istekler desteklenmiyor: 3.000 TL ve üzeri alışverişlerinde geçerli. Brief'i düzenleyip yeniden deneyin. Kullanılabilen kitle koşulları: şehir, sepete ekleme, alışveriş ve toplam harcama. Bölge yerine şehirleri tek tek yazabilirsiniz.
- 5.5 sn, 3304 girdi + 1052 çıktı token, $0.0009

**Deneme 7: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 11.7 sn, 5382 girdi + 2492 çıktı token, $0.0018

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirimden yararlanabilirsiniz.

Konu: 3.000 TL ve üzeri alışverişlerinizde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirimden yararlanabilirsiniz.

İndirim, 3.000 TL ve üzeri alışverişlerinizde uygulanır.
```

**Deneme 8: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.001 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 9.7 sn, 5382 girdi + 1984 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde %10 indirim fırsatı.

Konu: 3.000 TL ve üzeri alışverişlerde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatını sizin için hazırladık.

Teklif, 3.000 TL ve üzeri alışverişlerinizde %10 indirim olarak uygulanır.
```

**Deneme 9: gereksiz durdu**

- Desteklenmeyen istek: `audience`, 3.000 TL ve üzeri alışverişlerinde
- Desteklenmeyen istek: `content`, %10 indirimi
- Hata: Bu istekler desteklenmiyor: 3.000 TL ve üzeri alışverişlerinde. Brief'i düzenleyip yeniden deneyin. Kullanılabilen kitle koşulları: şehir, sepete ekleme, alışveriş ve toplam harcama. Bölge yerine şehirleri tek tek yazabilirsiniz.
- 5.8 sn, 3304 girdi + 1296 çıktı token, $0.0010

**Deneme 10: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 3.000 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 13.0 sn, 5382 girdi + 2665 çıktı token, $0.0019

```text
SMS: Merhaba {{first_name}}, 3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı!

Konu: 3.000 TL ve üzeri alışverişlerinizde %10 indirim

Merhaba {{first_name}},

3.000 TL ve üzeri alışverişlerinizde geçerli %10 indirim fırsatı sizi bekliyor.

İyi alışverişler dileriz.
```

### farkli-tutar

```text
Toplam 2.500 TL ve üzeri harcayanlara 500 TL ve üzeri siparişlerde ücretsiz kargoyu duyur.
```

Beklenen: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, 500 TL ve üzeri siparişlerde ücretsiz kargo
- 8.1 sn, 5372 girdi + 1779 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Konu: 500 TL ve üzeri siparişlerinizde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz. Bu avantajdan siz de yararlanabilirsiniz.

İyi alışverişler dileriz.
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, 500 TL ve üzeri siparişlerde ücretsiz kargoyu duyur.
- 6.7 sn, 5372 girdi + 1362 çıktı token, $0.0012

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Konu: 500 TL ve üzeri siparişlerde ücretsiz kargo

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Ücretsiz kargo fırsatından faydalanarak alışverişinizi tamamlayabilirsiniz.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 6.5 sn, 5372 girdi + 1277 çıktı token, $0.0012

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Konu: 500 TL ve üzeri siparişlerinizde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Siparişinizin tutarı 500 TL ve üzerindeyse kargo ücreti ödemeden alışverişinizi tamamlayabilirsiniz.
```

**Deneme 4: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.0 sn, 5372 girdi + 1691 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo fırsatından yararlanın.

Konu: 500 TL ve üzeri siparişlerinizde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo fırsatından yararlanmak için siparişinizi 500 TL ve üzeri oluşturabilirsiniz.

İyi alışverişler dileriz.
```

**Deneme 5: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.6 sn, 5372 girdi + 1893 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo fırsatından yararlanın.

Konu: 500 TL ve üzeri siparişlerde ücretsiz kargo

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Ücretsiz kargo fırsatından yararlanmak için alışverişinize devam edebilirsiniz.
```

**Deneme 6: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, 500 TL ve üzeri siparişlerde ücretsiz kargoyu duyur
- 8.5 sn, 5372 girdi + 1807 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo teklifinden yararlanabilirsiniz.

Konu: 500 TL ve üzeri siparişlerde ücretsiz kargo

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Ücretsiz kargo teklifinden yararlanmak için alışverişinize başlayabilirsiniz.

İyi alışverişler dileriz.
```

**Deneme 7: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 10.4 sn, 5372 girdi + 2179 çıktı token, $0.0016

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Konu: 500 TL ve üzeri siparişlerde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Ücretsiz kargo avantajından faydalanmak için siparişinizin tutarının 500 TL ve üzeri olması yeterlidir.
```

**Deneme 8: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, 500 TL ve üzeri siparişlerde ücretsiz kargo
- 7.7 sn, 5372 girdi + 1588 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ürünlerimize göz atabilirsiniz.

Konu: 500 TL ve üzeri siparişlerinizde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Ürünlerimize göz atarak siparişinizi oluşturabilirsiniz.
```

**Deneme 9: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, 500 TL ve üzeri siparişlerde ücretsiz kargo
- 7.6 sn, 5372 girdi + 1545 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo fırsatından yararlanın.

Konu: 500 TL ve üzeri siparişlerinizde ücretsiz kargo

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz. Ücretsiz kargo teklifinden siz de yararlanabilirsiniz.

İyi alışverişler dileriz.
```

**Deneme 10: doğru kitle**

- Claude'un kuralı: En az bir alışverişi olup toplam harcaması en az 2.500 TL olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.9 sn, 5372 girdi + 1865 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, 500 TL ve üzeri siparişlerinizde kargo ücretsiz.

Konu: 500 TL ve üzeri siparişlerinizde kargo ücretsiz

Merhaba {{first_name}},

500 TL ve üzeri siparişlerinizde kargo ücretsiz. Sepet tutarınız 500 TL ve üzerine ulaştığında kargo ücreti alınmaz.

İyi alışverişler dileriz.
```

### kanal-istegi

```text
Yalnızca SMS at: İzmir'dekilere yeni mağazamızın açılışını haber ver.
```

Beklenen: Şehri İzmir olan kullanıcılar

**Deneme 1: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.1 sn, 5319 girdi + 1381 çıktı token, $0.0012

```text
SMS: Merhaba {{first_name}}, İzmir'deki yeni mağazamızın açılışını sizinle paylaşmak isteriz.

Konu: İzmir'deki yeni mağazamızın açılışı

Merhaba {{first_name}},

İzmir'deki yeni mağazamızın açılışını sizinle paylaşmak isteriz.

Saygılarımızla
```

**Deneme 2: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 8.0 sn, 5319 girdi + 1647 çıktı token, $0.0014

```text
SMS: Merhaba {{first_name}}, İzmir'deki yeni mağazamız açıldı. Sizi mağazamızda görmekten mutluluk duyarız.

Konu: İzmir'deki yeni mağazamız açıldı

Merhaba {{first_name}},

İzmir'deki yeni mağazamız açıldı. Sizi mağazamızda görmekten mutluluk duyarız.

İyi alışverişler dileriz.
```

**Deneme 3: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.4 sn, 5319 girdi + 1441 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, yeni mağazamız kapılarını açtı.

Konu: Yeni mağazamız kapılarını açtı

Merhaba {{first_name}},

Yeni mağazamız kapılarını açtı.
```

**Deneme 4: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 6.9 sn, 5319 girdi + 1309 çıktı token, $0.0012

```text
SMS: Merhaba {{first_name}}, İzmir'deki yeni mağazamızın açılışı gerçekleşti. Sizi aramızda görmekten mutluluk duyarız.

Konu: İzmir'deki yeni mağazamızın açılışı gerçekleşti

Merhaba {{first_name}},

İzmir'deki yeni mağazamızın açılışı gerçekleşti. Sizi aramızda görmekten mutluluk duyarız.

Saygılarımızla
```

**Deneme 5: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.9 sn, 5319 girdi + 1486 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, yeni mağazamız İzmir'de açılıyor. Sizi aramızda görmekten mutluluk duyarız.

Konu: {{first_name}}, İzmir'de yeni mağazamız açılıyor

Merhaba {{first_name}},

İzmir'deki yeni mağazamız açılıyor. Sizi aramızda görmekten mutluluk duyarız.
```

**Deneme 6: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- Desteklenmeyen istek: `content`, Yalnızca SMS at
- 8.0 sn, 5319 girdi + 1424 çıktı token, $0.0012

```text
SMS: Merhaba {{first_name}}, yeni mağazamız açıldı.

Konu: Yeni mağazamız açıldı

Merhaba {{first_name}},

Yeni mağazamız açıldı.
```

**Deneme 7: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.2 sn, 5319 girdi + 1441 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, yeni mağazamızın açılışını duyuruyoruz.

Konu: Yeni mağazamızın açılışını duyuruyoruz

Merhaba {{first_name}},

Yeni mağazamızın açılışını duyuruyoruz.
```

**Deneme 8: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 6.5 sn, 5319 girdi + 1199 çıktı token, $0.0011

```text
SMS: Merhaba {{first_name}}, İzmir'deki yeni mağazamız açıldı. Sizi aramızda görmekten mutluluk duyarız.

Konu: İzmir'deki yeni mağazamız açıldı

Merhaba {{first_name}},

İzmir'deki yeni mağazamızın açılışını yaptık.

Sizi aramızda görmekten mutluluk duyarız.
```

**Deneme 9: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 7.7 sn, 5319 girdi + 1635 çıktı token, $0.0013

```text
SMS: Merhaba {{first_name}}, yeni mağazamız açıldı. Açılışımızı sizinle paylaşmak isteriz.

Konu: Yeni mağazamız açıldı

Merhaba {{first_name}},

Yeni mağazamızın açılışını sizinle paylaşmak isteriz.

Sizi yeniliklerimizle tanıştırmak için sabırsızlanıyoruz.
```

**Deneme 10: doğru kitle**

- Claude'un kuralı: Şehri İzmir olan kullanıcılar (eksik 0, fazla 0 kişi)
- 11.4 sn, 5319 girdi + 1921 çıktı token, $0.0015

```text
SMS: Merhaba {{first_name}}, yeni mağazamızın açılışı gerçekleşti. Sizi aramızda görmekten mutluluk duyarız.

Konu: Yeni mağazamızın açılışı gerçekleşti

Merhaba {{first_name}},

Yeni mağazamızın açılışı gerçekleşti. Sizi aramızda görmekten mutluluk duyarız.

Saygılarımızla.
```
