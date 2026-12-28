import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import config from './testdata/config.json?raw'
import realStream from './testdata/generate.sse?raw'

enableAutoUnmount(afterEach)

const example = JSON.parse(config).examples[0].brief as string
const segment = { description: 'Bütün kullanıcılar', everyone: false, recipients: 1234, sms_recipients: 1000, email_recipients: 900, warnings: ['Kitle seçiminde kullanılmadı: "yarın".'] }
const content = { campaign_id: 12, version_id: 1, sms: 'Son SMS', email_subject: 'Son konu', email_body: 'Son gövde', warnings: ['Metin uyarısı'] }

beforeEach(() => {
  sessionStorage.clear()
  history.replaceState(null, '', '/')
})

// open sayfayı açar. send akışa olay yazar, requests üretim isteklerinin gövdeleridir.
async function open() {
  const requests: string[] = []
  let stream!: ReadableStreamDefaultController
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/campaigns') return new Response('{"campaigns":[]}') // liste recent.test.ts içinde
    if (url.startsWith('/api/campaigns/')) return new Promise(() => {}) // önizleme campaign.test.ts'te sınanır
    requests.push(init.body as string)
    return new Response(new ReadableStream({ start: (controller) => { stream = controller } }))
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  const raw = async (text: string) => {
    stream.enqueue(new TextEncoder().encode(text))
    await flushPromises()
  }
  return {
    page,
    requests,
    raw,
    send: (name: string, data: unknown) => raw(`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`),
    drop: async () => {
      stream.error(new TypeError('network error'))
      await flushPromises()
    },
    write: (text: string) => page.get('textarea').setValue(text),
    submit: async () => {
      await page.get('form').trigger('submit')
      await flushPromises()
    },
    stage: () => page.get('.stage [role=status]').text(),
    failure: () => page.get('.stage [role=alert]').text(),
    value: () => (page.get('textarea').element as HTMLTextAreaElement).value,
  }
}

test('gerçek akış baştan sona: taslak, reset, son metin, yeni adres', async () => {
  const { page, raw, write, submit, requests } = await open()
  await write('  Geri çağır.\n')
  await submit()
  expect(requests).toEqual(['{"brief":"Geri çağır."}'])
  const [before, after] = realStream.split('event: reset')
  await raw(before)
  expect(page.get('.bubble').text()).toContain('%50 indirim')
  expect(page.get('.audience').text()).toContain('Son 60 günde alışveriş yapmayan kullanıcılar')
  await raw('event: reset' + after)
  expect(location.pathname).toBe('/campaigns/7')
  expect(page.get('.bubble').text()).toContain('%20 indirim')
  const title = document.activeElement!
  expect(title.textContent).toBe('Kampanya 7')
  expect(document.getElementById(title.getAttribute('aria-describedby')!)?.textContent).toBe('Kaydedildi')
  expect(page.text()).toContain("İlk metinde sorun vardı. Brief'te olmayan oran: %50. Metin bu yüzden bir kez yeniden yazıldı.")
})

test('reset üç taslağı da siler ve sebebini yazar', async () => {
  const { page, send, write, submit, stage } = await open()
  await write('Duyur')
  await submit()
  await send('segment', segment)
  for (const field of ['sms', 'email_subject', 'email_body']) await send('text', { field, text: `taslak-${field}` })
  expect(page.get('.texts').text().match(/taslak-/g)).toHaveLength(3)
  await send('reset', { reason: 'LLM şu an yoğun, 2 saniye sonra yeniden denenecek.', note: 'LLM yoğundu.' })
  expect(page.get('.texts').text()).not.toContain('taslak-')
  expect(stage()).toBe('LLM şu an yoğun, 2 saniye sonra yeniden denenecek.')
  await send('text', { field: 'sms', text: 'ikinci' })
  expect(page.get('.bubble').text()).toBe('ikinci')
  expect(stage()).toContain('yoğun') // sebep, yeni metin gelince kaybolmaz

  await send('content', content)
  const shown = page.get('.texts').text()
  for (const text of ['Son SMS', 'Son konu', 'Son gövde']) expect(shown).toContain(text)
  expect(shown).not.toContain('ikinci')
  expect(page.text()).toContain('Metin uyarısı')
  expect(page.text()).toContain('Kitle seçiminde kullanılmadı: "yarın".')
  expect(page.text()).toContain('1.234 kişi')
})

test('boş sayfada yalnızca brief ve örnekler vardır, üretimde örneklerin yerini sonuç alır', async () => {
  const { page, send, drop, write, submit } = await open()
  const shown = (selector: string) => page.get(selector).isVisible()
  expect(page.get('label[for=brief]').text()).toBe('Kime, ne göndermek istiyorsunuz?')
  expect([shown('.examples'), shown('.audience'), shown('.texts')]).toEqual([true, false, false])
  expect(shown('.stage [role=status]')).toBe(true) // gizli olsaydı ilk aşama okunmazdı
  await write('Duyur')
  await submit()
  expect([shown('.examples'), shown('.audience'), shown('.texts')]).toEqual([false, true, true])
  // İsim notu baştan durur: metinle birlikte gelseydi kutuları iterdi.
  expect(page.get('.texts').text()).toContain('{{first_name}} yerine alıcının adı yazılır')
  await send('segment', segment)
  await drop()
  expect([shown('.examples'), shown('.audience'), shown('.texts')]).toEqual([true, true, false])
})

test('bağlantı koparsa hata görünür, taslak silinir, brief kalır ve yeniden denenir', async () => {
  const { page, send, drop, write, submit, failure, value, requests } = await open()
  await write('Duyur')
  await submit()
  await send('text', { field: 'sms', text: 'yarım' })
  await drop()
  expect(failure()).toContain('bağlantı kesildi')
  expect(page.find('.bubble').exists()).toBe(false)
  expect(value()).toBe('Duyur')
  expect(location.pathname).toBe('/')
  await submit()
  expect(failure()).toBe('')
  expect(requests).toHaveLength(2)
})

test('üretim sürerken ikinci basış yeni istek atmaz', async () => {
  const { page, write, submit, value, requests } = await open()
  await write('Duyur')
  page.get('form').trigger('submit')
  page.get('form').trigger('submit') // ekran daha güncellenmeden
  await flushPromises()
  await submit()
  await page.get('.examples button').trigger('click')
  expect(requests).toHaveLength(1)
  expect(value()).toBe('Duyur')
  expect(page.get('[type=submit]').text()).toBe('Üretiliyor…')
})

test('sayfa yenilenince brief durur, üretim başlamaz', async () => {
  const first = await open()
  await first.write('Yarım kalan brief')
  await first.submit()
  first.page.unmount()
  const second = await open()
  expect(second.value()).toBe('Yarım kalan brief')
  expect(second.requests).toHaveLength(0)
})

// Sunucu kırpılmış metnin Unicode karakterlerini sayar (TestLongestBriefIsAccepted).
test.each([
  ['boş', '', '0 / 2.000', false],
  ['yalnızca boşluk', ' \n\t ', '0 / 2.000', false],
  ['2.000 emoji', '😀'.repeat(2000), '2.000 / 2.000', true],
  ['2.001 emoji', '😀'.repeat(2001), '2.001 / 2.000', false],
  ['2.000 harf ve boşluklar', `  ${'ş'.repeat(2000)}\n`, '2.000 / 2.000', true],
])('%s: sayaç ve gönderim', async (_, text, count, sent) => {
  const { page, write, submit, requests } = await open()
  await write(text)
  expect(page.get('#brief-count').text()).toBe(count)
  await submit()
  expect(requests).toHaveLength(sent ? 1 : 0)
  expect(page.get('#brief-invalid').text() === '').toBe(sent)
  if (!sent) expect(document.activeElement?.id).toBe('brief')
})

test('geri düğmesi brief\'e, ileri düğmesi sonuca döner', async () => {
  const { page, send, write, submit, value, requests } = await open()
  await write('Duyur')
  await submit()
  await send('segment', segment)
  await send('content', content)
  const move = async (step: () => void) => {
    const moved = new Promise((resolve) => addEventListener('popstate', resolve, { once: true }))
    step()
    await moved
    await flushPromises()
  }
  await move(() => history.back())
  expect(page.get('form').isVisible()).toBe(true)
  expect(value()).toBe('Duyur')
  expect(document.activeElement?.id).toBe('brief')
  await move(() => history.forward())
  expect(page.get('form').isVisible()).toBe(false)
  expect(page.text()).toContain('Kampanya 12')
  await page.get('a[href="/"]').trigger('click')
  await flushPromises()
  expect(value()).toBe('Duyur')
  expect(requests).toHaveLength(1)
})

test('sonuçtaki metin yeniden yazılmış değilse öyle denmez', async () => {
  const { page, send, write, submit } = await open()
  const reset = { reason: 'Yeniden yazılıyor', note: 'sebep' }
  await write('Duyur')
  await submit()
  await send('reset', reset) // kitle yeniden denendi, metin henüz yoktu
  await send('segment', segment)
  await send('content', content)
  expect(page.text()).not.toContain('yeniden yazıldı')

  history.replaceState(null, '', '/')
  dispatchEvent(new PopStateEvent('popstate'))
  await flushPromises()
  await submit()
  await send('segment', segment)
  for (const field of ['sms', 'email_subject', 'email_body'] as const) await send('text', { field, text: content[field] })
  await send('reset', reset)
  await send('content', content) // ikinci deneme daha kötüydü, sunucu ilk metni tuttu
  expect(page.text()).toContain('Son SMS')
  expect(page.text()).not.toContain('yeniden yazıldı')
})

test('akan metin okunan bölgelerin dışındadır, aşamalar içindedir', async () => {
  const { page, send, write, submit, stage } = await open()
  await write('Duyur')
  await submit()
  expect(stage()).toBe('Brief okunuyor, kitle seçiliyor…')
  await send('segment', segment)
  expect(stage()).toBe('Kitle seçildi: 1.234 kişi. Metinler yazılıyor…')
  for (const field of ['sms', 'email_subject', 'email_body']) await send('text', { field, text: 'akan' })
  expect(stage()).toBe('Kitle seçildi: 1.234 kişi. Metinler yazılıyor…')
  for (const live of page.findAll('[role=status], [role=alert], [role=log], [aria-live]')) expect(live.text()).not.toContain('akan')
})

test('metindeki HTML yazı olarak görünür', async () => {
  const { page, send, write, submit } = await open()
  const html = '<img src=x onerror=alert(1)><b>kalın</b>'
  await write('Duyur')
  await submit()
  await send('segment', { ...segment, description: html, warnings: [html] })
  for (const field of ['sms', 'email_subject', 'email_body']) await send('text', { field, text: html })
  expect(page.find('img').exists()).toBe(false)
  await send('content', { ...content, sms: html, email_subject: html, email_body: html, warnings: [html] })
  expect(page.find('img').exists()).toBe(false)
  expect(page.get('.bubble').text()).toBe(html)
  expect(page.get('.mail-open').text()).toBe(html + html)
})

test('desteklenmeyen brief ayrı durur ve açıklanır', async () => {
  const { page, value } = await open()
  const [ready, unsupported] = page.findAll('.examples')
  expect(ready.findAll('button')).toHaveLength(4)
  expect(ready.text()).not.toContain('Ege')
  expect(unsupported.text()).toContain('Desteklenmeyen istek örneği')
  expect(unsupported.get('button').text()).toContain('Ege bölgesi')
  await ready.get('button').trigger('click')
  expect(value()).toBe(example)
  expect(document.activeElement?.textContent).toBe('Kampanya üret')
})
