import { tokenStore } from '@/api/http'

type Handler = (payload: any) => void

/**
 * Thin WebSocket client for the Go hub.
 * The hub expects `?token=` (or the `bearer.<token>` subprotocol) and speaks
 * JSON frames of the shape `{ "event": string, "data": {...} }`.
 */
class Socket {
  private ws: WebSocket | null = null
  private handlers = new Map<string, Set<Handler>>()
  private queue: string[] = []
  private retry = 0
  private timer: number | null = null
  private manualClose = false
  private heartbeat: number | null = null

  get connected() {
    return this.ws?.readyState === WebSocket.OPEN
  }

  connect() {
    const token = tokenStore.access()
    if (!token || this.connected) return
    this.manualClose = false
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/ws?token=${encodeURIComponent(token)}`)
    this.ws = ws

    ws.onopen = () => {
      this.retry = 0
      while (this.queue.length) ws.send(this.queue.shift() as string)
      this.heartbeat = window.setInterval(() => this.send('ping', {}), 25_000)
    }
    ws.onmessage = (evt) => {
      let frame: { event?: string; data?: unknown }
      try {
        frame = JSON.parse(evt.data)
      } catch {
        return
      }
      if (!frame.event) return
      this.handlers.get(frame.event)?.forEach((h) => h(frame.data))
      this.handlers.get('*')?.forEach((h) => h(frame))
    }
    ws.onclose = () => {
      if (this.heartbeat) window.clearInterval(this.heartbeat)
      this.ws = null
      if (this.manualClose) return
      this.retry = Math.min(this.retry + 1, 6)
      this.timer = window.setTimeout(() => this.connect(), 500 * 2 ** this.retry)
    }
    ws.onerror = () => ws.close()
  }

  close() {
    this.manualClose = true
    if (this.timer) window.clearTimeout(this.timer)
    this.ws?.close()
    this.ws = null
  }

  on(event: string, handler: Handler): () => void {
    if (!this.handlers.has(event)) this.handlers.set(event, new Set())
    this.handlers.get(event)!.add(handler)
    return () => this.handlers.get(event)?.delete(handler)
  }

  send(event: string, data: Record<string, unknown> = {}) {
    const frame = JSON.stringify({ event, data })
    if (this.connected) this.ws!.send(frame)
    else if (this.queue.length < 50) this.queue.push(frame)
  }
}

export const socket = new Socket()
