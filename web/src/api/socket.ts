import { create, fromBinary, toBinary, type MessageInitShape } from '@bufbuild/protobuf'
import {
  ClientEnvelopeSchema,
  ServerEnvelopeSchema,
  type ServerEnvelope,
} from '../gen/tgtweaks/v1/protocol_pb'

export type Payload = NonNullable<MessageInitShape<typeof ClientEnvelopeSchema>['payload']>
export type Reply = ServerEnvelope['payload']
export type Link = 'connecting' | 'online' | 'offline'

/** Error with a stable code; texts live in errors.ts. */
export class ApiError extends Error {
  code: string
  retryAfter: number
  constructor(code: string, retryAfter = 0) {
    super(code)
    this.code = code
    this.retryAfter = retryAfter
  }
}

const PING_MS = 20_000
const REPLY_MS = 100_000

type Pending = { resolve: (r: Reply) => void; reject: (e: Error) => void; timer: number }

/** One reconnecting socket: numbered requests plus server pushes. */
export class Socket {
  onPush: (p: Reply) => void = () => {}
  onLink: (l: Link) => void = () => {}

  private ws?: WebSocket
  private nextId = 1n
  private pending = new Map<bigint, Pending>()
  private attempt = 0
  private retry = 0
  private heartbeat = 0
  private lastSeen = 0

  constructor() {
    // Phones freeze background tabs; check the link as soon as we're back.
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') this.wake()
    })
    window.addEventListener('online', () => this.wake())
  }

  connect() {
    clearTimeout(this.retry)
    this.drop()
    this.onLink('connecting')
    const ws = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/ws`, 'tgtweaks.v1')
    ws.binaryType = 'arraybuffer'
    this.ws = ws
    ws.onopen = () => {
      this.attempt = 0
      this.lastSeen = Date.now()
      this.onLink('online')
      this.heartbeat = window.setInterval(() => this.beat(), PING_MS)
    }
    ws.onmessage = (e: MessageEvent<ArrayBuffer>) => {
      this.lastSeen = Date.now()
      const env = fromBinary(ServerEnvelopeSchema, new Uint8Array(e.data))
      if (env.replyTo === 0n) return this.onPush(env.payload)
      const p = this.take(env.replyTo)
      if (!p) return
      if (env.payload.case === 'error') p.reject(new ApiError(env.payload.value.code, env.payload.value.retryAfterSec))
      else p.resolve(env.payload)
    }
    ws.onclose = () => {
      if (this.ws !== ws) return
      this.drop()
      this.onLink('offline')
      const delay = Math.min(15_000, 500 * 2 ** this.attempt++) * (0.7 + Math.random() * 0.6)
      this.retry = window.setTimeout(() => this.connect(), delay)
    }
  }

  request(payload: Payload): Promise<Reply> {
    const ws = this.ws
    if (ws?.readyState !== WebSocket.OPEN) return Promise.reject(new ApiError('OFFLINE'))
    const id = this.nextId++
    return new Promise((resolve, reject) => {
      const timer = window.setTimeout(() => this.take(id)?.reject(new ApiError('TELEGRAM_TIMEOUT')), REPLY_MS)
      this.pending.set(id, { resolve, reject, timer })
      ws.send(toBinary(ClientEnvelopeSchema, create(ClientEnvelopeSchema, { id, payload })))
    })
  }

  private take(id: bigint) {
    const p = this.pending.get(id)
    if (p) {
      clearTimeout(p.timer)
      this.pending.delete(id)
    }
    return p
  }

  private beat() {
    if (Date.now() - this.lastSeen > PING_MS * 2.5) return this.connect()
    this.request({ case: 'ping', value: {} }).catch(() => {})
  }

  private wake() {
    const s = this.ws?.readyState
    if (s === WebSocket.OPEN) this.beat()
    else if (s !== WebSocket.CONNECTING) this.connect()
  }

  private drop() {
    clearInterval(this.heartbeat)
    const ws = this.ws
    this.ws = undefined
    ws?.close()
    for (const id of [...this.pending.keys()]) this.take(id)?.reject(new ApiError('OFFLINE'))
  }
}

export const socket = new Socket()

/** Sends a request and checks the type of the answer. */
export async function call<C extends NonNullable<Reply['case']>>(payload: Payload, expect: C) {
  const r = await socket.request(payload)
  if (r.case !== expect) throw new ApiError('INTERNAL')
  return r.value as Extract<Reply, { case: C }>['value']
}
