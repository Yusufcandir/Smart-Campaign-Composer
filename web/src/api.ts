export interface Config {
  model: string // mock LLM çalışıyorsa "mock"
  examples: string[]
}

// getConfig cevap beklenen biçimde değilse de hata verir; yoksa mock uyarısı sessizce kaybolurdu.
export async function getConfig(): Promise<Config> {
  const response = await fetch('/api/config', { signal: AbortSignal.timeout(5000) })
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const config: Config = await response.json()
  if (!config.model) throw new Error('model yok')
  return config
}
