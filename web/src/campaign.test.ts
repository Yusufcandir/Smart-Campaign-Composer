import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import type { Campaign } from './api'
import approved from './testdata/campaign-approved.json?raw'
import blocked from './testdata/campaign-blocked.json?raw'
import normal from './testdata/campaign.json?raw'
import config from './testdata/config.json?raw'
import realStream from './testdata/generate.sse?raw'

enableAutoUnmount(afterEach)
beforeEach(() => sessionStorage.clear())

type Answer = (url: string, init: RequestInit) => Promise<Response>
const ok = (body: string): Answer => async () => new Response(body)

// open sayfayı verilen adreste açar. answer sonradan değiştirilebilir.
async function open(path: string, answer: Answer) {
  history.replaceState(null, '', path)
  const campaigns = vi.fn(answer)
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/generate') return new Response(realStream)
    return campaigns(url, init)
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  return { page, campaigns, left: () => page.get('.columns > div').text() }
}

async function goTo(path: string) {
  history.replaceState(null, '', path)
  dispatchEvent(new PopStateEvent('popstate'))
  await flushPromises()
}

// changed gerçek cevabın değiştirilmiş hâlidir.
function changed(change: (c: Campaign) => void, body = normal) {
  const c: Campaign = JSON.parse(body)
  change(c)
  return ok(JSON.stringify(c))
}

test('link açılınca önizleme görünür: sayılar, uzunluklar, uyarılar', async () => {
  const { page, campaigns, left } = await open('/campaigns/1', ok(normal))
  expect(campaigns).toHaveBeenCalledExactlyOnceWith('/api/campaigns/1', expect.anything())
  expect(page.get('form').isVisible()).toBe(false)
  expect(document.activeElement?.textContent).toBe('Kampanya 1')
  expect(left()).toContain("İstanbul'a %30 indirim")
  expect(left()).toContain('3 mesaj')
  expect(left()).toContain('ikinci, uyarı')
  expect(left()).not.toContain('onaylanamaz')
  expect(page.get('.audience').text()).toContain('Şehri İstanbul olan')
  expect(page.get('.counts').text()).toMatch(/2 kişi.*2 SMS alacak.*1 email alacak/)
  const [sms, email] = page.findAll('.facts').map((list) => list.text())
  expect(sms).toContain('1 kişinin kullanılabilir ismi yok')
  expect(sms).toContain('En uzun SMS: 31 / 160 karakter')
  expect(sms).toContain('en çok 1 parça, toplam 2 parça')
  expect(page.text()).toContain('Parça, uzun SMS')
  expect(email).toContain('İsmi olmayan alıcı yok.')
  expect(email).toContain('En uzun konu: 11 / 80')
  expect(email).toContain('En uzun gövde: 17 / 10.000')
  expect(page.text()).not.toMatch(/undefined|NaN/)
})

test('üç örnek kendi kutusunda gösterilir, kanallar birbirini değiştirmez', async () => {
  const { page } = await open('/campaigns/1', changed((c) => {
    c.preview!.examples.find((e) => e.channel === 'sms' && e.kind === 'longest')!.body = 'Merhaba Abdurrahmangazi, %30'
    c.preview!.examples.find((e) => e.channel === 'email' && e.kind === 'longest')!.subject = 'En uzun konu metni'
  }))
  const bubble = () => page.get('.bubble').text()
  expect(bubble()).toBe('Merhaba Ali, %30')
  expect(page.findAll('input[name=email]')).toHaveLength(2) // email'de ismi olmayan alıcı yok
  await page.get('input[name=sms][value=longest]').setValue()
  expect(bubble()).toBe('Merhaba Abdurrahmangazi, %30')
  await page.get('input[name=sms][value=fallback]').setValue()
  expect(bubble()).toBe('Merhaba Değerli Müşterimiz, %30')
  expect(page.get('.mail-open').text()).toContain('Merhaba Ali,')
  expect(page.get('.mail-open h4').text()).toBe('%30 indirim')
  await page.get('input[name=email][value=longest]').setValue()
  expect(page.get('.mail-open h4').text()).toBe('En uzun konu metni')
  expect(page.text()).not.toContain('{{first_name}}')
})

test('engelli kampanya: neden, değişen kitle, bütün kullanıcılar, kapalı kanal', async () => {
  const { page } = await open('/campaigns/2', ok(blocked))
  const [blockers, warnings] = page.findAll('section.notice')
  expect(blockers.text()).toContain('Bu kampanya onaylanamaz')
  expect(blockers.findAll('li')).toHaveLength(2)
  expect(blockers.text()).toContain('Kitle bu versiyon kaydedildikten sonra değişti')
  expect(blockers.text()).toContain('Kaydedildiğinde 2 kişiydi, bugün 4 kişi.')
  expect(blockers.text()).toContain('160 karakter sınırını aşıyor')
  expect(warnings.classes()).not.toContain('error')
  expect(warnings.text()).toContain("Brief'teki %30 oranı SMS metninde yok")
  expect(warnings.text()).not.toContain('sınırını aşıyor')
  expect(page.get('.audience strong').text()).toBe('Bütün kullanıcılar seçildi.')
  expect(page.text().match(/bütün kullanıcılar seçildi/gi)).toHaveLength(1)
  expect(page.get('.mail.closed .mail-open').text()).toContain('Merhaba {{first_name}}') // salt okunur durur
  expect(page.text()).toContain('Bu kanal kapalı, email gönderilmez.')
  expect(page.findAll('h3').map((h) => h.text())).toContain('Email kapalı')
  expect(page.findAll('input[name=email]')).toHaveLength(0)
  expect(page.get('.facts').text()).toContain('Metinde isim geçmiyor.')
  expect(page.get('.facts .invalid').text()).toContain('161 / 160')
})

test('kapalı SMS kendi kutusunda yazar', async () => {
  const { page } = await open('/campaigns/1', changed((c) => {
    c.version.sms.enabled = false
    c.preview!.sms = null
    c.preview!.examples = c.preview!.examples.filter((e) => e.channel === 'email')
  }))
  expect(page.get('.phone.closed .bubble').text()).toBe('Merhaba {{first_name}}, %30')
  expect(page.text()).toContain('Bu kanal kapalı, SMS gönderilmez.')
  expect(page.get('.counts').text()).toContain('0 SMS alacak')
  expect(page.get('.mail-open').text()).toContain('Merhaba Ali,')
})

test('kimsenin ismi yoksa ismi olmayanların metniyle açılır', async () => {
  const { page } = await open('/campaigns/1', changed((c) => {
    c.preview!.examples = c.preview!.examples.filter((e) => e.kind !== 'first')
  }))
  expect(page.get('.bubble').text()).toBe('Merhaba Değerli Müşterimiz, %30')
  expect(page.findAll('input[name=sms]')).toHaveLength(2)
  expect(page.get<HTMLInputElement>('input[name=sms][value=fallback]').element.checked).toBe(true)
})

test('alıcısı olmayan açık kanalın metni yine görünür', async () => {
  const { page } = await open('/campaigns/1', changed((c) => {
    c.preview!.sms!.recipients = 0
    c.preview!.examples = c.preview!.examples.filter((e) => e.channel === 'email')
  }))
  expect(page.get('.bubble').text()).toBe('Merhaba {{first_name}}, %30')
  expect(page.findAll('.facts')).toHaveLength(1)
})

test('onaylanmış kampanya: zaman, mesaj sayısı ve onaylanan metinler', async () => {
  const { page, left } = await open('/campaigns/1', ok(approved))
  expect(page.get('.approved').text()).toContain('25 Aralık 2026')
  expect(page.get('.approved').text()).toContain('3 mesaj')
  expect(page.get('.bubble').text()).toBe('Merhaba {{first_name}}, %30')
  expect(page.get('.mail-open').text()).toContain('%30 indirim')
  expect(page.get('.counts').text()).toBe('2 kişi')
  expect(left()).not.toContain('Henüz hiçbir mesaj')
  expect(page.find('section.notice').exists()).toBe(false)
  expect(page.find('.work').exists()).toBe(false) // düzenleme ve kanal kutuları yok
})

const timeout: Answer = () => Promise.reject(new DOMException('', 'TimeoutError'))
test.each<[string, string, Answer, string, number, boolean]>([
  ['olmayan kampanya', '99', async () => new Response('{"code":"not_found"}', { status: 404 }), 'Bu numarayla bir kampanya yok', 1, false],
  ['geçersiz numara', 'abc', ok(normal), 'numarası geçersiz', 0, false],
  ['sunucu hatası', '1', async () => new Response('{}', { status: 500 }), 'Sunucuda bir hata oluştu (HTTP 500)', 1, true],
  ['cevap vermeyen sunucu', '1', timeout, '10 saniye içinde cevap vermedi', 1, true],
  ['kapalı sunucu', '1', () => Promise.reject(new TypeError()), 'Sunucudan cevap alınamadı', 1, true],
  ['bozuk cevap', '1', ok('{}'), 'Sunucudan cevap alınamadı', 1, true],
])('%s: kendi hatası görünür', async (_, id, answer, want, requests, retry) => {
  const { page, campaigns } = await open(`/campaigns/${id}`, answer)
  expect(page.get('.columns [role=alert]').text()).toContain(want)
  expect(campaigns).toHaveBeenCalledTimes(requests)
  expect(page.find('.texts').exists() && page.get('.texts').isVisible()).toBe(false)
  expect(page.find('.columns .notice button').exists()).toBe(retry)
  if (!retry) return
  campaigns.mockImplementation(ok(normal))
  const button = page.get<HTMLButtonElement>('.columns .notice button')
  button.element.focus() // jsdom tıklamada odağı kendisi taşımaz
  await button.trigger('click')
  await flushPromises()
  expect(page.get('.columns [role=alert]').text()).toBe('')
  expect(page.get('.bubble').text()).toBe('Merhaba Ali, %30')
  expect(document.activeElement?.textContent).toBe('Kampanya 1')
})

test('sayfa cevabı en çok 10 saniye bekler', async () => {
  const stop = new AbortController()
  const limit = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(stop.signal)
  const { page } = await open('/campaigns/1', (_, init) =>
    new Promise((_, reject) => init.signal!.addEventListener('abort', () => reject(init.signal!.reason))))
  expect(limit).toHaveBeenLastCalledWith(10_000)
  expect(page.get('.columns [role=status]').text()).toBe('Önizleme yükleniyor…')
  stop.abort(new DOMException('', 'TimeoutError'))
  await flushPromises()
  expect(page.get('.columns [role=alert]').text()).toContain('10 saniye')
  limit.mockRestore()
})

test('üretimden sonra önizleme yüklenemezse son metin kalır, düğme yeniden yükler', async () => {
  const { page, campaigns, left } = await open('/', async () => new Response('{}', { status: 500 }))
  await page.get('textarea').setValue('Geri çağır')
  await page.get('form').trigger('submit')
  await flushPromises()
  expect(campaigns).toHaveBeenCalledExactlyOnceWith('/api/campaigns/7', expect.anything())
  expect(left()).toContain('Sunucuda bir hata oluştu')
  expect(page.get('.bubble').text()).toContain('%20 indirim')

  campaigns.mockImplementation(() => new Promise(() => {}))
  const button = page.get('.columns .notice button')
  expect(button.text()).toBe('Önizlemeyi yeniden yükle')
  await button.trigger('click')
  await button.trigger('click') // yüklenirken ikinci basış yeni istek atmaz
  expect(campaigns).toHaveBeenCalledTimes(2)
  expect(page.get('.bubble').text()).toContain('%20 indirim')
})

test('üretimden sonra ve yenilenince aynı önizleme görünür', async () => {
  const { page } = await open('/', ok(normal))
  await page.get('textarea').setValue('Geri çağır')
  await page.get('form').trigger('submit')
  await flushPromises()
  const result = page.get('.columns .result').html()
  expect(page.get('.bubble').text()).toBe('Merhaba Ali, %30')
  expect(page.text()).toContain("Metin bir kez yeniden yazıldı: Brief'te olmayan oran: %50")
  page.unmount()

  const again = await open('/campaigns/7', ok(normal))
  expect(again.page.get('.columns .result').html()).toBe(result)
  expect(again.page.text()).not.toContain('yeniden yazıldı') // sebep kaydedilmez
  expect(again.page.text()).not.toContain('kaydedildi')
})

test('geç gelen cevap başka kampanyayı göstermez', async () => {
  const answers: Record<string, (response: Response) => void> = {}
  const { page, left } = await open('/campaigns/1', (url) => new Promise((resolve) => (answers[url] = resolve)))
  await goTo('/campaigns/2')
  answers['/api/campaigns/2'](new Response(blocked))
  await flushPromises()
  answers['/api/campaigns/1'](new Response(normal))
  await flushPromises()
  expect(left()).toContain('Kampanya 2')
  expect(left()).toContain('Bu kampanya onaylanamaz')
  expect(page.get('.bubble').text()).toBe('ş'.repeat(161))
})

test('kayıtlı metindeki HTML yazı olarak görünür', async () => {
  const html = '<img src=x onerror=alert(1)>'
  const { page } = await open('/campaigns/1', changed((c) => {
    c.brief = c.version.audience = html
    c.preview!.warnings = c.preview!.blockers = [html]
    for (const e of c.preview!.examples) e.subject = e.body = html
  }))
  expect(page.find('img').exists()).toBe(false)
  expect(page.get('.bubble').text()).toBe(html)
})
