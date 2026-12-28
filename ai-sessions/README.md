# AI oturum kayıtları

Uygulama iki Claude Code oturumunda geliştirildi. Kayıtlar ham `.jsonl` biçimindedir; tek değişiklik aşağıdaki maskelemedir.

| Kayıt | Tarih | Commit'ler | Kapsam |
|---|---|---|---|
| `e6cf3c50-df0a-40eb-9dd3-c4789e1f0eef.jsonl` | 24-26 Aralık 2026 | `efc85e8` - `3dbb82f` | Backend |
| `7d5c10ba-7fd9-457c-a1cf-07fa4741ef9a.jsonl` | 26 Aralık 2026 ve sonrası | `487b9b3` ve sonrası | Arayüz ve sonraki bütün işler |

**Backend oturumu:** mimari kararlar, servis iskeleti, veritabanı şeması ve seed, mock provider, kitle kuralı ve sorgusu, mesaj şablonları, mock LLM ve Claude istemcisi, kampanyanın kaydı, önizlemesi, düzenlenmesi ve onayı, worker'ın hız sınırı, yeniden deneme ve 429 davranışı.

**Arayüz ve sonrası:** Vue arayüzü, gönderim durumu, metrikler, `make eval` ve gerçek Claude ölçümleri, prompt düzeltmeleri, harcama tutarı ve gereksiz sepet denetimleri, kampanya listesi ve silme, teslim hazırlığı. Bu oturumda backend'de de değişiklik yapıldı.

## Maskeleme

Maskelenen değerin yerinde `[MASKELENDİ: tür]` yazar. Konuşmadan satır silinmedi, metin kısaltılmadı veya özetlenmedi.

- **Maskelenenler:** kişisel email adresleri, Claude hesabının ve organizasyonunun kimlik numaraları, case metnine giden bağlantı.
- **Görseller:** `7d5c10ba` kaydındaki 10 tam ekran görüntüsünde üstteki tarayıcı çubuğu (sekmeler, adres çubuğu, yer imleri) ve alttaki görev çubuğu düz griyle kapatıldı, çünkü kişisel bilgi gösteriyorlardı. Uygulamanın göründüğü alan değişmedi. Aynı görüntülerin maskeleme sırasında yan yana konduğu 2 kontrol sayfasında da bu çubuklar kapatıldı. Diğer görseller aynen duruyor.
- **Arandı, bulunmadı:** gerçek API key, token, şifre, telefon numarası ve kişisel takip bağlantısı.
- **Bilerek bırakılanlar:** uygulamanın sahte `@example.com` adresleri ve `+90 000` numaraları, testlerdeki uydurma key'ler ve yerel veritabanının repoda da yazan şifresi.

## Paylaşılmayan oturum

Geliştirme oturumlarına verdiğim prompt'ların çoğunu ayrı bir Claude Code oturumunda hazırlattım. Ne istediğimi orada anlattım, Claude bunu geliştirme oturumuna verilecek prompt'a çevirdi.
