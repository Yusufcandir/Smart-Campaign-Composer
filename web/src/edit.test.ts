import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import App from './App.vue'
import type { Campaign, Edit } from './api'
import approvedAnswer from './testdata/campaign-approved.json?raw'
import normal from './testdata/campaign.json?raw'
import config from './testdata/config.json?raw'
import answers from './testdata/edits.jsonl?raw'

enableAutoUnmount(afterEach)
const lines = answers.trim().split('\n')
const saved = lines.slice(0, 3).map((line) => JSON.parse(line) as Campaign)
const [invalid, stale, alreadyApproved] = lines.slice(3)
const lost = () => Promise.reject(new DOMException('', 'TimeoutError'))
const reply = (body: string, status = 200) => async () => new Response(body, { status })

let ask: ReturnType<typeof vi.fn>
beforeEach(() => {
  ask = vi.fn(() => false)
  vi.stubGlobal('confirm', ask)
})

// version gerçek cevabın başka bir versiyonudur.
function version(id: number, change: (v: Campaign['version']) => void = () => {}) {
  const c: Campaign = JSON.parse(normal)
  c.version.id = id
  change(c.version)
  if (!c.version.sms.enabled) c.preview!.sms = null
  if (!c.version.email.enabled) c.preview!.email = null
  c.preview!.examples = c.preview!.examples.filter((e) => c.version[e.channel].enabled)
  return JSON.stringify(c)
}

async function open(first = normal) {
  history.replaceState(null, '', '/')
  history.pushState(null, '', '/campaigns/1')
  const read = vi.fn<() => Promise<Response>>(reply(first))
  const write = vi.fn<(body: string, signal: AbortSignal) => Promise<Response>>()
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/config') return new Response(config)
    if (url === '/api/campaigns') return new Response('{"campaigns":[]}') // liste recent.test.ts içinde
    if (url.endsWith('/status')) return new Promise<Response>(() => {}) // gönderim ekranı sending.test.ts içinde
    if (init.method !== 'POST') return read()
    expect(url).toBe('/api/campaigns/1/versions')
    return write(init.body as string, init.signal!)
  })
  const page = mount(App, { attachTo: document.body })
  await flushPromises()
  const field = (name: string) => page.get<HTMLInputElement>(`[id="${name}"]`)
  const click = async (text: string) => {
    const button = page.findAll('.columns button').find((b) => b.text() === text)!
    button.element instanceof HTMLElement && button.element.focus()
    await button.trigger('click')
    await flushPromises()
  }
  return {
    page,
    read,
    write,
    field,
    click,
    box: (channel: string) => page.get<HTMLInputElement>(`#channel-${channel}`),
    toggle: async (channel: string) => {
      const box = page.get<HTMLInputElement>(`#channel-${channel}`)
      await box.setValue(!box.element.checked)
      await flushPromises()
    },
    type: (name: string, text: string) => field(name).setValue(text),
    save: async () => {
      await page.get('form.edit').trigger('submit')
      await flushPromises()
    },
    // Düzenlerken hata formda, yoksa onay düğmesinin üstündedir; ikisinde birden yazmaz.
    alert: () => page.findAll('.edit [role=alert], .decision [role=alert]').map((a) => a.text()).join(''),
    status: () => page.get('.decision > [role=status]').text(),
    sent: (n = 0) => JSON.parse(write.mock.calls[n][0]) as Edit & { base_version_id: number },
    focused: () => document.activeElement?.id || document.activeElement?.textContent,
  }
}

test('metin kartın içinde yazılır, ikinci önizleme yoktur, kayıt son versiyona gider', async () => {
  const { page, write, click, type, save, sent, focused, status } = await open()
  await click('Düzenle')
  expect(focused()).toBe('sms.body')
  await type('sms.body', 'Yeni SMS')
  await type('email.subject', 'Yeni konu')
  expect(page.text()).not.toContain('ekleyin')
  await type('email.body', 'Yeni gövde')
  expect(page.text()).toContain('{{first_name}} ekleyin') // hiçbir metinde isim kalmadı
  expect(page.get<HTMLTextAreaElement>('.message.sms textarea.bubble').element.value).toBe('Yeni SMS')
  expect(page.findAll('.message.mail input, .message.mail textarea').map((f) => (f.element as HTMLInputElement).value)).toEqual(['Yeni konu', 'Yeni gövde'])
  expect(page.findAll('.bubble')).toHaveLength(1)
  expect(page.find('.columns .mail-open').exists() || page.find('.pick').exists()).toBe(false)
  expect(page.find('.facts').exists()).toBe(false) // sayılar kayıtlı metne aittir

  write.mockImplementation(reply(version(2, (v) => (v.sms.body = 'Yeni SMS')), 201))
  await save()
  expect(sent()).toEqual({ base_version_id: 1, sms: { body: 'Yeni SMS' }, email: { subject: 'Yeni konu', body: 'Yeni gövde' } })
  expect(page.find('form.edit').exists()).toBe(false)
  expect(status()).toBe('Değişiklik kaydedildi.')
  expect(focused()).toBe('Düzenle')
  await click('Düzenle')
  await save()
  expect(sent(1).base_version_id).toBe(2)
})

// Kayıt cevapları gerçek API'dendir; sayaç kaydetmeden aynı sayıyı bulmalı.
test.each([
  ['isim yok', saved[0]],
  ['iki kez isim', saved[1]],
  ['emoji', saved[2]],
])('sayaç kayıttan sonraki uzunlukla aynıdır: %s', async (_, after) => {
  const { page, write, field, click, type, save } = await open(JSON.stringify(saved[0]))
  await click('Düzenle')
  await type('sms.body', after.version.sms.body)
  await type('email.subject', after.version.email.subject)
  await type('email.body', after.version.email.body)
  const counters = ['sms.body', 'email.subject', 'email.body'].map((name) => page.get(`[id="${name}-count"]`).text().replace('En uzun isimle ', ''))
  const { sms, email } = after.preview!
  expect(counters).toEqual([`${sms!.max_length} / 160 karakter`, `${email!.subject.max_length} / 80 karakter`, `${email!.body.max_length} / 10.000 karakter`])
  expect(field('sms.body').attributes('aria-describedby')).toContain('sms.body-count')
  write.mockImplementation(reply(JSON.stringify(after), 201))
  await save()
  const facts = page.get('.result').text() // sınırı aşan ayrıntıların dışındadır
  for (const text of counters) expect(facts).toContain(text)
})

test('kayıttan sonra gelen yeni uyarı görünür ve onayı engellemez', async () => {
  const { page, write, click, save } = await open()
  const warning = "4.000 TL brief'te kitle koşulu, ama SMS metninde geçiyor. Teklifin koşulu gibi okunabilir, onaylamadan önce kontrol edin."
  expect(page.text()).not.toContain(warning)
  const after: Campaign = JSON.parse(version(2))
  after.preview!.warnings.push(warning)
  write.mockImplementation(reply(JSON.stringify(after), 201))
  await click('Düzenle')
  await save()
  expect(page.get('.main section.notice').text()).toContain(warning)
  expect(page.get<HTMLButtonElement>('.decision button').element.disabled).toBe(false)
})

test('sınırı aşan metin yazarken söylenir ve yine kaydedilir', async () => {
  const { page, write, click, type, save } = await open()
  await click('Düzenle')
  const over = () => page.get('[id="sms.body-over"]').text()
  await type('sms.body', 'a'.repeat(142) + '{{first_name}}') // 18 karakterlik yedek hitapla tam 160
  expect(over()).toBe('')
  await type('sms.body', 'a'.repeat(143) + '{{first_name}}')
  expect(over()).toContain('onaylanamaz')
  expect(page.get('[id="sms.body-count"]').text()).toContain('161 / 160')
  expect(page.get('[id="sms.body-count"]').classes()).toContain('invalid')
  write.mockImplementation(reply(version(2), 201))
  await save()
  expect(write).toHaveBeenCalledTimes(1)
})

test('alan hatası kendi alanının altında görünür, odak ilk hatalı alana gider', async () => {
  const { page, write, field, click, type, save, focused, alert } = await open()
  await click('Düzenle')
  await type('sms.body', '{{ad}}')
  await type('email.subject', ' ')
  write.mockImplementation(reply(invalid, 422))
  await save()
  expect(page.get('[id="sms.body-error"]').text()).toContain('bilinmeyen alan: {{ad}}')
  expect(page.get('[id="email.subject-error"]').text()).toBe('Email konusu boş olamaz')
  expect(page.get('[id="email.body-error"]').text()).toBe('')
  expect(field('sms.body').attributes('aria-invalid')).toBe('true')
  expect(alert()).toContain('Metin kaydedilmedi')
  expect(focused()).toBe('sms.body')
  expect(field('sms.body').element.value).toBe('{{ad}}')
  await type('sms.body', 'düzeldi')
  expect(page.get('[id="sms.body-error"]').text()).toBe('')
  write.mockImplementation(reply('{"code":"invalid_content","message":"x","fields":{"email.subject":"boş"}}', 422))
  await save()
  expect(focused()).toBe('email.subject')
})

test('kayıt sürerken ikinci basış istek atmaz, alanlar ve Vazgeç kilitlenir', async () => {
  const { page, write, field, click, type, save } = await open()
  await click('Düzenle')
  await type('sms.body', 'Yeni')
  write.mockImplementation(() => new Promise(() => {}))
  page.get('form.edit').trigger('submit')
  page.get('form.edit').trigger('submit') // ekran güncellenmeden
  await flushPromises()
  await save()
  await click('Vazgeç')
  expect(write).toHaveBeenCalledTimes(1)
  expect(page.get('form.edit [type=submit]').text()).toBe('Kaydediliyor…')
  expect(field('sms.body').attributes('readonly')).toBeDefined()
  expect(field('sms.body').element.value).toBe('Yeni')
})

test('kaydın cevabı gelmezse son hâl okunur', async () => {
  const { page, read, write, field, click, type, save, alert, status, sent } = await open()
  await click('Düzenle')
  await type('sms.body', 'Yeni')
  write.mockImplementation(lost)
  await save() // sunucudaki versiyon hâlâ 1
  expect(alert()).toContain('Değişiklik henüz kaydedilmemiş görünüyor')
  expect(field('sms.body').element.value).toBe('Yeni')

  read.mockImplementation(lost)
  await save()
  expect(alert()).toContain('kaydedilip kaydedilmediği bilinmiyor')
  expect(field('sms.body').element.value).toBe('Yeni')

  // İlk istek aslında kaydedilmiş: yeniden basınca çakışma gibi görünmez.
  write.mockImplementation(reply(stale, 409))
  read.mockImplementation(reply(version(2, (v) => (v.sms.body = 'Yeni'))))
  await save()
  expect(sent(2).base_version_id).toBe(1)
  expect(page.find('.conflict').exists()).toBe(false)
  expect(page.find('form.edit').exists()).toBe(false)
  expect(status()).toBe('Değişiklik kaydedildi.')
})

test('cevap vermeyen kayıt 10 saniye sonra bırakılır', async () => {
  const { write, click, type, save, alert, page } = await open()
  await click('Düzenle')
  await type('sms.body', 'Yeni')
  const limit = new AbortController()
  const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValueOnce(limit.signal)
  write.mockImplementation((_, signal) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))))
  await save()
  expect(timeout).toHaveBeenCalledWith(10_000)
  expect(page.get('form.edit [type=submit]').text()).toBe('Kaydediliyor…')
  limit.abort()
  await flushPromises()
  timeout.mockRestore()
  expect(alert()).toContain('Sunucudan cevap gelmedi')
  expect(page.get('form.edit [type=submit]').text()).toBe('Kaydet')
})

test.each<[string, () => Promise<Response>, string]>([
  ['sunucu hatası', reply('{"code":"internal","message":"İşlem tamamlanamadı. Yeniden deneyin."}', 500), 'İşlem tamamlanamadı'],
  ['403 düz metin', reply('cross-origin', 403), 'HTTP 403'],
])('kayıtta %s: metin kalır, sebep yazar', async (_, answer, want) => {
  const { write, field, click, type, save, alert } = await open()
  await click('Düzenle')
  await type('sms.body', 'Yeni')
  write.mockImplementation(answer)
  await save()
  expect(alert().split(want)).toHaveLength(2) // yalnızca bir yerde yazar
  expect(field('sms.body').element.value).toBe('Yeni')
})

const move = async (step: () => void) => {
  const moved = new Promise((resolve) => addEventListener('popstate', resolve, { once: true }))
  step()
  await moved
  await flushPromises()
}

test('kaydedilmemiş değişiklik varken çıkış uyarır, yoksa uyarmaz', async () => {
  const { page, field, click, type } = await open()
  const exit = () => {
    const event = new Event('beforeunload', { cancelable: true })
    dispatchEvent(event)
    return event.defaultPrevented
  }
  const back = async () => {
    await page.get('a[href="/"]').trigger('click')
    await flushPromises()
  }
  await click('Düzenle')
  expect(exit()).toBe(false)
  await type('sms.body', 'Yeni')
  expect(exit()).toBe(true)

  await back()
  expect(ask).toHaveBeenCalledTimes(1)
  expect(location.pathname).toBe('/campaigns/1')
  await move(() => history.back())
  expect(ask).toHaveBeenCalledTimes(2)
  expect(location.pathname).toBe('/campaigns/1')
  expect(field('sms.body').element.value).toBe('Yeni')

  await click('Vazgeç') // kayıtlı metne döner
  expect(page.get('.bubble').text()).toBe('Merhaba Ali, %30')
  expect(document.activeElement?.textContent).toBe('Düzenle')
  expect(exit()).toBe(false)
  await click('Düzenle')
  expect(field('sms.body').element.value).toBe('Merhaba {{first_name}}, %30')

  await type('sms.body', 'Yeni')
  ask.mockReturnValue(true)
  await move(() => history.back())
  expect(location.pathname).toBe('/')
  expect(exit()).toBe(false)
  expect(ask).toHaveBeenCalledTimes(3)
})

test('üretim, düzenlenen metni sormadan ekrandan kaldırmaz', async () => {
  const { page, click, type, field } = await open()
  await click('Düzenle')
  await type('sms.body', 'Yeni')
  const form = page.findComponent({ name: 'BriefForm' })
  form.vm.$emit('generated', { brief: 'b', audience: {}, content: { campaign_id: 9 } })
  await flushPromises()
  expect(ask.mock.calls[0][0]).toContain('Kampanya 9 üretildi')
  expect(location.pathname).toBe('/campaigns/1')
  expect(field('sms.body').element.value).toBe('Yeni')
})

async function openConflict(change: (v: Campaign['version']) => void, first = normal) {
  const p = await open(first)
  await p.click('Düzenle')
  p.write.mockImplementation(reply(stale, 409))
  p.read.mockImplementation(reply(version(5, change)))
  return p
}

test('çakışmada iki metin yan yana görünür, benim metnimle devam edilir', async () => {
  const p = await openConflict((v) => {
    v.sms.body = 'Onların SMS'
    v.email.enabled = false
  })
  await p.type('sms.body', 'Benim SMS')
  await p.type('email.body', 'Benim gövde')
  await p.save()
  const [mine, theirs] = p.page.findAll('.side').map((s) => s.text())
  expect(mine).toContain('Benim SMS')
  expect(mine).toContain('Benim gövde')
  expect(theirs).toContain('Onların SMS')
  expect(theirs).toContain('Email metni (kapalı)')
  expect(mine).not.toContain('(kapalı)')
  expect(p.page.get('.conflict .notice').text()).toContain('Son versiyonda email kapatılmış')
  expect(p.focused()).toBe('conflict-title')
  expect(p.page.text()).not.toMatch(/\d mesajı gönder/) // sayı ve uyarılar eski versiyonundu
  expect(p.page.text()).not.toContain('Uyarılar')
  expect(p.page.text()).not.toMatch(/\d+ kişi/)
  expect(p.page.find('.channels').exists() || p.page.find('.columns .tag:not(.warn)').exists()).toBe(false)
  // Konu aynı, SMS ve gövde farklı; iki tarafta da yazar.
  for (const side of p.page.findAll('.side')) expect(side.findAll('h4').map((h) => h.text().endsWith('farklı'))).toEqual([true, false, true])
  await p.page.get('a[href="/"]').trigger('click')
  expect(ask).toHaveBeenCalledTimes(1) // metin hâlâ kaydedilmedi

  await p.click('Benim metnimle devam et')
  expect(p.field('sms.body').element.value).toBe('Benim SMS')
  expect(p.page.find('[id="email.body"]').exists()).toBe(false)
  p.write.mockImplementation(reply(version(6), 201))
  await p.save()
  expect(p.sent(1)).toEqual({ base_version_id: 5, sms: { body: 'Benim SMS' }, email: null })
})

test('çakışmada son versiyon alınır', async () => {
  const p = await openConflict((v) => (v.email.body = 'Onların gövdesi'))
  await p.type('sms.body', 'Benim SMS')
  await p.save()
  expect(p.page.find('.conflict .notice').exists()).toBe(false) // kanallar aynı
  await p.click('Son versiyonu al')
  expect(p.page.find('form.edit').exists()).toBe(false)
  expect(p.page.text()).not.toContain('Benim SMS')
  await p.click('Düzenle')
  expect(p.field('email.body').element.value).toBe('Onların gövdesi')
  await p.save()
  expect(p.sent(1).base_version_id).toBe(5)
})

test('çakışmada bende kapalı olan kanalın metni son versiyondan gelir', async () => {
  const p = await openConflict((v) => (v.email.body = 'Onların gövdesi'), version(1, (v) => (v.email.enabled = false)))
  expect(p.page.find('[id="email.body"]').exists()).toBe(false)
  await p.type('sms.body', 'Benim SMS')
  await p.save()
  expect(p.page.get('.conflict .notice').text()).toContain('Son versiyonda email açılmış')
  await p.click('Benim metnimle devam et')
  expect(p.field('email.body').element.value).toBe('Onların gövdesi')
  expect(p.field('sms.body').element.value).toBe('Benim SMS')
})

test('bu sırada onaylandıysa onaylanan versiyon gösterilir', async () => {
  const p = await open()
  await p.click('Düzenle')
  await p.type('sms.body', 'Benim SMS')
  p.write.mockImplementation(reply(alreadyApproved, 409))
  p.read.mockImplementation(reply(approvedAnswer))
  await p.save()
  expect(p.page.get('.approved').text()).toContain('Onaylandı')
  expect(p.status()).toContain('Değişikliğiniz kaydedilmedi')
  expect(p.page.get('.bubble').text()).toBe('Merhaba {{first_name}}, %30')
  expect(p.page.find('form.edit').exists()).toBe(false)
  expect(p.page.find('.channels').exists()).toBe(false)
  expect(p.focused()).toBe('approved')
})

test('kutu hemen kaydeder, kapalı kanal aynı metinle açılır', async () => {
  const p = await open()
  let finish!: (r: Response) => void
  p.write.mockImplementation(() => new Promise((resolve) => (finish = resolve)))
  await p.toggle('email')
  expect(p.sent()).toEqual({ base_version_id: 1, sms: { body: 'Merhaba {{first_name}}, %30' }, email: null })
  expect(p.box('email').element.checked).toBe(false)
  expect(p.box('sms').element.disabled).toBe(true)
  await p.click('Düzenle')
  expect(p.page.find('form.edit').exists()).toBe(false)
  finish(new Response(version(2, (v) => (v.email.enabled = false)), { status: 201 }))
  await flushPromises()
  expect(p.status()).toBe('Email kapatıldı.')
  expect(p.focused()).toBe('channel-email')
  expect(p.page.get('.mail.closed .mail-open').text()).toContain('Merhaba {{first_name}}')

  // Son açık kanal kapatılamaz.
  expect(p.box('sms').element.disabled).toBe(true)
  expect(p.box('email').element.disabled).toBe(false)
  expect(p.page.get('#channel-note').text()).toContain('Son açık kanal kapatılamaz')

  p.write.mockImplementation(reply(version(3), 201))
  await p.toggle('email')
  expect(p.sent(1)).toEqual({ base_version_id: 2, sms: { body: 'Merhaba {{first_name}}, %30' }, email: { subject: '%30 indirim', body: 'Merhaba {{first_name}},\n\n%30' } })
  expect(p.status()).toBe('Email açıldı.')
  expect(p.page.get('#channel-note').text()).toBe('')
})

test('kutu kaydedilemezse eski hâline döner ve sebep yazar', async () => {
  const p = await open()
  p.write.mockImplementation(reply('{"code":"internal","message":"İşlem tamamlanamadı."}', 500))
  await p.toggle('sms')
  expect(p.box('sms').element.checked).toBe(true)
  expect(p.box('sms').element.disabled).toBe(false)
  expect(p.alert()).toBe('İşlem tamamlanamadı.')

  // Başka yerde değiştiyse son versiyonun kanalları görünür.
  p.write.mockImplementation(reply(stale, 409))
  p.read.mockImplementation(reply(version(5, (v) => (v.sms.body = 'Onların SMS'))))
  await p.toggle('sms')
  expect(p.box('sms').element.checked).toBe(true)
  expect(p.alert()).toContain('Kampanya başka bir yerde değiştirilmiş')
  expect(p.page.find('.conflict').exists()).toBe(false)
})

test('metin düzenlenirken kutular kapalıdır', async () => {
  const p = await open()
  await p.click('Düzenle')
  expect(p.box('sms').element.disabled && p.box('email').element.disabled).toBe(true)
  expect(p.page.get('#channel-note').text()).toContain('Metin düzenlenirken')
  await p.click('Vazgeç')
  expect(p.box('sms').element.disabled || p.box('email').element.disabled).toBe(false)
})

test('kapalı kanal düzenlenmez, metni kartında durur', async () => {
  const p = await open(version(1, (v) => (v.email.enabled = false)))
  await p.click('Düzenle')
  expect(p.page.find('[id="email.body"]').exists()).toBe(false)
  expect(p.page.get('.mail.closed .mail-open').text()).toContain('Merhaba {{first_name}}')
  expect(p.field('sms.body').element.value).toBe('Merhaba {{first_name}}, %30')
})
