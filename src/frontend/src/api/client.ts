/**
 * Unified Dual-Mode RPC & Event Client.
 * Automatically routes to Wails IPC in Desktop mode (zero TCP ports)
 * and falls back to HTTP /api/* + SSE /api/events in Docker/Web mode.
 */

interface WailsWindow extends Window {
  go?: {
    service?: {
      AppService?: Record<string, (...args: unknown[]) => Promise<unknown>>
    }
  }
  runtime?: {
    EventsOn?: (eventName: string, callback: (data: unknown) => void) => () => void
    EventsOff?: (eventName: string) => void
  }
}

export function isDesktopRuntime(): boolean {
  const w = window as WailsWindow
  return Boolean(w.go?.service?.AppService)
}

export async function callBackend<T = void>(method: string, ...args: unknown[]): Promise<T> {
  const w = window as WailsWindow
  const binding = w.go?.service?.AppService
  if (binding) {
    const fn = binding[method]
    if (typeof fn !== 'function') {
      throw new Error(`Wails binding missing method: ${method}`)
    }
    return (await fn(...args)) as T
  }

  const response = await fetch(`/api/${encodeURIComponent(method)}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ args }),
  })

  const payload = (await response.json()) as {
    ok: boolean
    data?: T
    error?: string
  }

  if (!response.ok || !payload.ok) {
    throw new Error(payload.error || `HTTP ${response.status}`)
  }
  return payload.data as T
}

type Listener = (data: unknown) => void
const webListeners = new Map<string, Set<Listener>>()
let sharedEventSource: EventSource | null = null

function ensureWebEventSource() {
  if (sharedEventSource || isDesktopRuntime() || typeof EventSource === 'undefined') {
    return
  }
  sharedEventSource = new EventSource('/api/events')
  sharedEventSource.onmessage = (ev) => {
    try {
      const parsed = JSON.parse(ev.data) as { event: string; data: unknown }
      const handlers = webListeners.get(parsed.event)
      if (handlers) {
        handlers.forEach((cb) => cb(parsed.data))
      }
    } catch {
      // Ignore malformed frames
    }
  }
  sharedEventSource.onerror = () => {
    // EventSource reconnects natively
  }
}

export function subscribeBackendEvent<T>(eventName: string, handler: (data: T) => void): () => void {
  const w = window as WailsWindow
  if (isDesktopRuntime() && w.runtime?.EventsOn) {
    const off = w.runtime.EventsOn(eventName, (d) => handler(d as T))
    return () => {
      if (typeof off === 'function') off()
    }
  }

  ensureWebEventSource()
  let set = webListeners.get(eventName)
  if (!set) {
    set = new Set()
    webListeners.set(eventName, set)
  }
  const wrapped: Listener = (d) => handler(d as T)
  set.add(wrapped)
  return () => {
    set?.delete(wrapped)
  }
}

export function formatError(err: unknown): string {
  if (err instanceof Error) return err.message
  return String(err)
}
