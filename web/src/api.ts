export interface Example {
  brief: string
  unsupported: boolean // desteklenmeyen istek içerir, bilerek hata verir
}

export interface Config {
  model: string // mock LLM çalışıyorsa "mock"
  examples: Example[]
}

// getConfig cevap beklenen biçimde değilse de hata verir; yoksa mock uyarısı sessizce kaybolurdu.
export async function getConfig(): Promise<Config> {
  const response = await fetch('/api/config', { signal: AbortSignal.timeout(5000) })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const config: Config = await response.json()
  if (!config.model) throw new Error('model yok')
  return config
}

export interface Texts {
  sms: string
  email_subject: string
  email_body: string
}

export interface Audience {
  description: string
  recipients: number
  sms_recipients: number
  email_recipients: number
  warnings: string[]
}

export interface Content extends Texts {
  campaign_id: number
  warnings: string[]
}

export type GenerateEvent =
  | { name: 'start'; data: { model: string } }
  | { name: 'segment'; data: Audience }
  | { name: 'text'; data: { field: keyof Texts; text: string } }
  | { name: 'reset'; data: { reason: string } }
  | { name: 'content'; data: Content }
  | { name: 'error'; data: { message: string } }

// Sunucunun olay göndermeden geçirebileceği en uzun süre 75 saniyedir (internal/generate/generate.go).
const maxSilence = 90_000

// generate olayları sırayla bildirir. content geldiyse null, gelmediyse gösterilecek hatayı döner.
export async function generate(brief: string, onEvent: (event: GenerateEvent) => void): Promise<string | null> {
  const silence = new AbortController()
  let timer = 0
  const wait = () => {
    clearTimeout(timer)
    timer = window.setTimeout(() => silence.abort(), maxSilence)
  }
  wait()
  try {
    const response = await fetch('/api/generate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ brief }),
      signal: silence.signal,
    })
    if (!response.ok) {
      const answer = await response.json().catch(() => null) // 403 ve proxy hataları JSON değildir
      return answer?.message ?? `Sunucu isteği kabul etmedi (HTTP ${response.status}).`
    }
    const reader = response.body!.getReader()
    const decoder = new TextDecoder()
    let rest = '' // henüz tamamlanmamış olay
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      const events = (rest + decoder.decode(value, { stream: true })).split('\n\n')
      rest = events.pop()!
      for (const text of events) {
        wait()
        const [, name, data] = /^event: (\w+)\ndata: (.*)$/s.exec(text)!
        const event = { name, data: JSON.parse(data) } as GenerateEvent
        if (event.name === 'error') return event.data.message
        onEvent(event)
        if (event.name === 'content') return null
      }
    }
  } catch {
    if (silence.signal.aborted) return `Sunucu ${maxSilence / 1000} saniyedir cevap vermiyor, beklemekten vazgeçildi. Yeniden deneyin.`
  } finally {
    clearTimeout(timer)
  }
  return 'Sunucuyla bağlantı kesildi. Uygulamanın açık olduğunu kontrol edip yeniden deneyin.'
}
