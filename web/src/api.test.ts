import { afterEach, expect, test, vi } from 'vitest'
import { generate, type GenerateEvent } from './api'
import realStream from './testdata/generate.sse?raw'
import unsupportedStream from './testdata/unsupported.sse?raw'

const bytes = new TextEncoder().encode(realStream)

function answer(chunks: Uint8Array[]) {
  vi.stubGlobal('fetch', async () => new Response(new ReadableStream({
    start(stream) {
      for (const chunk of chunks) stream.enqueue(chunk)
      stream.close()
    },
  })))
}

async function read() {
  const events: GenerateEvent[] = []
  const error = await generate('brief', (event) => events.push(event))
  return { error, events }
}

afterEach(() => vi.useRealTimers())

// Bölünme noktası olayın, satırın veya iki byte'lık bir Türkçe harfin ortasına denk gelebilir.
test('akış nereden bölünürse bölünsün aynı okunur', async () => {
  answer([...bytes].map((_, i) => bytes.subarray(i, i + 1)))
  const { error, events } = await read()
  expect(error).toBeNull()
  expect(events.map((e) => e.name).filter((name) => name !== 'text')).toEqual(['start', 'segment', 'reset', 'content'])
  expect(events[1].data).toMatchObject({ description: 'Son 60 günde alışveriş yapmayan kullanıcılar', recipients: 3 })
  const last = events.at(-1)!.data as Record<string, unknown>
  const second = events.slice(events.findIndex((e) => e.name === 'reset'))
  for (const field of ['sms', 'email_subject', 'email_body']) {
    expect(second.map((e) => (e.name === 'text' && e.data.field === field ? e.data.text : '')).join('')).toBe(last[field])
  }
  expect(last.sms).toBe('Merhaba {{first_name}}, sizi yeniden görmek isteriz! %20 indirimle alışveriş yapabilirsiniz.')

  for (let i = 1; i < bytes.length; i++) {
    answer([bytes.subarray(0, i), bytes.subarray(i)])
    expect(await read(), `bölünme ${i}`).toEqual({ error, events })
  }
})

test('sunucunun hata olayı olduğu gibi döner', async () => {
  answer([new TextEncoder().encode(unsupportedStream)])
  expect((await read()).error).toContain('Bu istekler desteklenmiyor: Ege bölgesi.')
})

test.each<[string, () => Promise<Response>, string]>([
  ['sunucuya ulaşılamıyor', () => Promise.reject(new TypeError('Failed to fetch')), 'bağlantı kesildi'],
  ['content olayı yarım', async () => new Response(realStream.slice(0, -10)), 'bağlantı kesildi'],
  ['400', async () => new Response('{"code":"bad_request","message":"Brief boş olamaz."}', { status: 400 }), 'Brief boş olamaz.'],
  ['403 düz metin', async () => new Response('cross-origin request', { status: 403 }), 'HTTP 403'],
])('%s: gösterilecek hata döner', async (_, fetch, want) => {
  vi.stubGlobal('fetch', fetch)
  expect((await read()).error).toContain(want)
})

// Backend en çok 75 saniye susabilir; süre her olayda baştan başlar.
test('sunucu 90 saniye susarsa istek iptal edilir', async () => {
  vi.useFakeTimers()
  let stream!: ReadableStreamDefaultController
  let signal!: AbortSignal
  vi.stubGlobal('fetch', async (_: string, init: RequestInit) => {
    signal = init.signal!
    return new Response(new ReadableStream({
      start(controller) {
        stream = controller
        signal.addEventListener('abort', () => controller.error(signal.reason))
      },
    }))
  })
  let error: string | null | undefined
  generate('brief', () => {}).then((result) => (error = result))
  await vi.advanceTimersByTimeAsync(80_000)
  stream.enqueue(new TextEncoder().encode('event: reset\ndata: {"reason":"yoğun"}\n\n'))
  await vi.advanceTimersByTimeAsync(89_000)
  expect(error).toBeUndefined()
  expect(signal.aborted).toBe(false)
  await vi.advanceTimersByTimeAsync(1_000)
  expect(error).toContain('90 saniyedir cevap vermiyor')
  expect(signal.aborted).toBe(true)
})
