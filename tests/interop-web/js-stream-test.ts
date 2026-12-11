import assert from 'node:assert/strict'
import { ChildProcess, spawn } from 'node:child_process'
import { getEventListeners } from 'node:events'
import http from 'node:http'
import { AddressInfo } from 'node:net'
import path from 'node:path'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { mock } from 'node:test'

import * as tsStreamClient from './streamClient.gen'
// @ts-expect-error generated JS client has no declaration file
import * as jsStreamClient from './streamClient.gen.mjs'
import type {
  StreamServer,
  StreamShapesResponse,
  WatchResponse,
  WebrpcStreamWriter,
  WebrpcServerOptions,
} from './streamServer.gen'
// The JavaScript server's twin of stream-test.ts: the same tests run against
// the JavaScript server generated from the same schema (streamServer.gen.mjs).
// Only the server under test changes; types still come from the TypeScript one.
// @ts-expect-error generated JS server has no declaration file
import { serveStreamRpc, StreamKind, StreamState, CountdownFailedError, ImmediateFailError } from './streamServer.gen.mjs'

// The client under test, TypeScript or JavaScript: the tests read these
// bindings when they run, and useClient switches them.
let { Stream: StreamClient, WebrpcError: ClientWebrpcError } = tsStreamClient
const useClient = (client: typeof tsStreamClient) => {
  ;({ Stream: StreamClient, WebrpcError: ClientWebrpcError } = client)
}

const baseTime = Date.UTC(2026, 0, 1, 0, 0, 0)
const b64 = (bytes: number[]) => Buffer.from(bytes).toString('base64')

const shape = (i: number): StreamShapesResponse =>
  i % 2 === 0
    ? {
        kind: StreamKind.Warn,
        state: StreamState.Open,
        data: b64([0, 1, 0xfe, 0xff]),
        optData: b64([0x42]),
        node: { id: i + 1, parent: { id: 100 } as any, next: { id: 101 } as any },
        optNode: { id: 200 } as any,
        note: 'present',
      }
    : {
        kind: StreamKind.Error,
        data: '',
        node: { id: i + 1 } as any,
      }

const baseService: StreamServer<null> = {
  async countdown(_ctx, req, stream) {
    for (let n = req.from; n > 0; n--) {
      await stream.write({ n, at: new Date(baseTime + n * 1000).toISOString() })
    }
  },
  async watch(_ctx, req, stream) {
    for (let i = 0; i < req.count; i++) {
      await stream.write({ key: req.key, seq: i + 1 })
    }
  },
  async countdownFail(_ctx, req, stream) {
    await stream.write({ n: req.from })
    throw new CountdownFailedError({ cause: `failed after ${req.from}` })
  },
  async pulse(_ctx, req, stream) {
    for (let i = 0; i < req.count; i++) {
      await stream.write({})
    }
  },
  async failImmediately() {
    throw new ImmediateFailError({ cause: 'failed before first item' })
  },
  async nullList(_ctx, _req, stream) {
    await stream.write({ items: [] })
    await stream.write({ items: ['a', 'b'] })
  },
  async streamShapes(_ctx, req, stream) {
    for (let i = 0; i < req.count; i++) {
      await stream.write(shape(i))
    }
  },
  async streamShapesSuccinct(_ctx, req, stream) {
    for (let i = 0; i < req.count; i++) {
      await stream.write({ ...shape(i), tags: i % 2 === 0 ? ['t1', 't2'] : [] })
    }
  },
}

const post = (method: string, body: unknown, init: RequestInit = {}) =>
  new Request(`http://x/rpc/Stream/${method}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    ...init,
  })

const flush = () => new Promise<void>((res) => setImmediate(res))
const listeners = (s: AbortSignal) => getEventListeners(s, 'abort').length
const noopCbs = { onMessage: () => {}, onError: () => {} }

const runInProcessTests = async (): Promise<void> => {
  console.log('==> JavaScript server streaming (in-process)')

  // 1. Framing and headers.
  {
    const r = (await serveStreamRpc(baseService, null, post('Watch', { key: 'a', count: 2 })))!
    assert.equal(r.status, 200)
    assert.equal(r.headers.get('Content-Type'), 'application/x-ndjson')
    assert.equal(r.headers.get('Cache-Control'), 'no-store')
    assert.equal(r.headers.get('X-Content-Type-Options'), 'nosniff')
    assert.equal(await r.text(), '\n{"key":"a","seq":1}\n{"key":"a","seq":2}\n')
  }

  // 2. Mid-stream error line matches Go key order.
  {
    const r = (await serveStreamRpc(baseService, null, post('CountdownFail', { from: 5 })))!
    assert.equal(r.status, 200)
    assert.equal(
      await r.text(),
      '\n{"n":5}\n{"webrpcError":{"error":"CountdownFailed","code":1000,"msg":"countdown failed","cause":"failed after 5","status":500}}\n',
    )
  }

  // 3. Plain Error becomes WebrpcEndpoint with message as cause.
  {
    const svc: StreamServer<null> = { ...baseService, async pulse() { throw new Error('boom') } }
    const r = (await serveStreamRpc(svc, null, post('Pulse', { count: 1 })))!
    assert.equal(
      await r.text(),
      '\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","cause":"boom","status":400}}\n',
    )
  }

  // 4. Empty cause is omitted.
  {
    const svc: StreamServer<null> = { ...baseService, async pulse() { throw new Error('') } }
    const r = (await serveStreamRpc(svc, null, post('Pulse', { count: 1 })))!
    assert.equal(
      await r.text(),
      '\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","status":400}}\n',
    )
  }

  // 5. Synchronous throw from a non-async method is an error line.
  {
    const svc = { ...baseService, pulse() { throw new Error('sync') } } as unknown as StreamServer<null>
    const r = (await serveStreamRpc(svc, null, post('Pulse', { count: 1 })))!
    assert.match(await r.text(), /"cause":"sync"/)
  }

  // 6. Unprintable thrown values still emit the fixed error line, end EOF, and abort signal.
  for (const thrown of [
    Object.create(null),
    { toString() { throw new Error('no') } },
    Object.defineProperty(new Error('x'), 'message', { get() { throw new Error('no') } }),
  ]) {
    let sig: AbortSignal | undefined
    const svc: StreamServer<null> = {
      ...baseService,
      async pulse(_c, _q, stream) {
        sig = stream.signal
        throw thrown
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Pulse', { count: 1 })))!
    assert.equal(
      await r.text(),
      '\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","status":400}}\n',
    )
    assert.equal(sig!.aborted, true)
  }

  // 7. Bad request is a plain JSON 400, not a stream.
  {
    const r = (await serveStreamRpc(baseService, null, post('Countdown', { from: 'x' })))!
    assert.equal(r.status, 400)
    assert.equal(r.headers.get('Content-Type'), 'application/json')
  }

  // 8. Backpressure and body.cancel() abort.
  {
    let written = 0
    let gotSignal: AbortSignal | undefined
    let rejected: unknown
    const firehose: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream: WebrpcStreamWriter<WatchResponse>) {
        gotSignal = stream.signal
        try {
          for (let i = 0; i < 1000; i++) {
            await stream.write({ key: 'k', seq: i })
            written++
          }
        } catch (err) {
          rejected = err
          throw err
        }
      },
    }
    const r = (await serveStreamRpc(firehose, null, post('Watch', { key: 'k', count: 1 }), { streamKeepAliveInterval: -1 }))!
    const reader = r.body!.getReader()
    await reader.read() // opening ping
    await reader.read() // item 0
    await new Promise((res) => setTimeout(res, 30))
    assert.ok(written <= 2, `writes ran ahead of reader: ${written}`)
    assert.equal(gotSignal!.aborted, false)
    await reader.cancel()
    await new Promise((res) => setTimeout(res, 20))
    assert.equal(gotSignal!.aborted, true)
    assert.equal((rejected as Error).name, 'WebrpcStreamFinished')
  }

  // 9. Lazy start: method does not start until the body is read.
  {
    let started = false
    const lazy: StreamServer<null> = { ...baseService, async pulse() { started = true } }
    const r = (await serveStreamRpc(lazy, null, post('Pulse', { count: 1 })))!
    await new Promise((res) => setTimeout(res, 20))
    assert.equal(started, false)
    await r.body!.cancel()
  }

  // 10. Single write at a time: overlapping write rejects before encoding; first write still goes out.
  {
    let second: any
    let encoded = false
    const probe = { key: 'b', get seq() { encoded = true; return 2 } }
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        const a = stream.write({ key: 'a', seq: 1 })
        await stream.write(probe as WatchResponse).catch((e) => { second = e })
        await a
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(await r.text(), '\n{"key":"a","seq":1}\n')
    assert.match(second?.message, /another write is waiting/)
    assert.equal(encoded, false)
  }

  // 11. 1000 unawaited writes send one line and reject 999.
  {
    let rejections = 0
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        const ps = []
        for (let i = 0; i < 1000; i++) {
          ps.push(stream.write({ key: 'k', seq: i }).catch(() => { rejections++ }))
        }
        await Promise.all(ps)
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(await r.text(), '\n{"key":"k","seq":0}\n')
    assert.equal(rejections, 999)
  }

  // 12. Method throws with a waiting write: writer closes, signal aborts, error line is sent.
  {
    let leaked: any
    let sig: AbortSignal | undefined
    let abortedAtThrow: boolean | undefined
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        sig = stream.signal
        stream.write({ key: 'k', seq: 1 }).catch((e) => {
          leaked = e
          abortedAtThrow = sig!.aborted
        })
        throw new Error('boom')
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(
      await r.text(),
      '\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","cause":"boom","status":400}}\n',
    )
    assert.equal(leaked?.name, 'WebrpcStreamFinished')
    assert.equal(abortedAtThrow, true)
    assert.equal(sig!.aborted, true)
  }

  // 13. Write after method returned: WebrpcStreamFinished, even for an unencodable value.
  {
    let w: WebrpcStreamWriter<WatchResponse> | undefined
    const svc: StreamServer<null> = { ...baseService, async watch(_c, _q, stream) { w = stream } }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(await r.text(), '\n')
    const cyclic: any = { key: 'k', seq: 1 }
    cyclic.self = cyclic
    let e1: any
    let e2: any
    await w!.write({ key: 'k', seq: 1 }).catch((e) => { e1 = e })
    await w!.write(cyclic).catch((e) => { e2 = e })
    assert.equal(e1?.name, 'WebrpcStreamFinished')
    assert.equal(e2?.name, 'WebrpcStreamFinished')
    assert.equal(w!.signal.aborted, true)
  }

  // 14. Unencodable value while open: write rejects, next write still works.
  {
    let errSeen: any
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        const cyclic: any = { key: 'k', seq: 1 }
        cyclic.self = cyclic
        await stream.write(cyclic).catch((err) => { errSeen = err })
        await stream.write({ key: 'k', seq: 2 })
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(await r.text(), '\n{"key":"k","seq":2}\n')
    assert.equal(errSeen?.name, 'TypeError')
  }
  // A message whose toJSON() returns undefined, or anything but an object, is not
  // a JSON object line either: write rejects, and the stream stays valid NDJSON.
  for (const bad of [undefined, 5, 'x', [1]]) {
    let errSeen: any
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        await stream.write({ toJSON: () => bad } as any).catch((err) => { errSeen = err })
        await stream.write({ key: 'k', seq: 2 })
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 })))!
    assert.equal(await r.text(), '\n{"key":"k","seq":2}\n', String(bad))
    assert.equal(errSeen?.name, 'TypeError', String(bad))
    assert.equal(errSeen?.message, 'webrpc: a stream message must encode to a JSON object')
  }

  // 15. Abort paths: already-aborted request, signal already aborted at helper, abort during decoding, mid-stream abort.
  {
    let started = false
    const svc: StreamServer<null> = { ...baseService, async pulse() { started = true } }
    const req = post('Pulse', { count: 1 })
    Object.defineProperty(req, 'signal', { value: AbortSignal.abort(new DOMException('gone', 'AbortError')) })
    // The request body isn't read once the request has aborted: a 499, and the method never starts.
    const r = (await serveStreamRpc(svc, null, req))!
    assert.equal(r.status, 499)
    assert.equal((await r.json()).cause, 'request aborted while reading the body')
    assert.equal(started, false)
  }
  {
    let started = false
    const svc: StreamServer<null> = { ...baseService, async pulse() { started = true } }
    const ac = new AbortController()
    let bodyCtl!: ReadableStreamDefaultController<Uint8Array>
    const slow = new ReadableStream<Uint8Array>({
      start(c) {
        bodyCtl = c
        c.enqueue(new TextEncoder().encode('{"count"'))
      },
    })
    const req = new Request('http://x/rpc/Stream/Pulse', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: slow,
      duplex: 'half',
      signal: ac.signal,
    } as RequestInit)
    const p = serveStreamRpc(svc, null, req)
    await flush()
    ac.abort()
    bodyCtl.error(ac.signal.reason)
    // The abort settles the body read: the client went away (499).
    const r = (await p)!
    assert.equal(r.status, 499)
    assert.equal(started, false)
  }
  {
    const ac = new AbortController()
    let rejected: any
    let sig: AbortSignal | undefined
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        sig = stream.signal
        try {
          for (;;) await stream.write({ key: 'k', seq: 1 })
        } catch (e) {
          rejected = e
        }
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 }, { signal: ac.signal })))!
    const reader = r.body!.getReader()
    await reader.read()
    await reader.read()
    ac.abort()
    await flush()
    let readErr = ''
    try {
      await reader.read()
    } catch (e) {
      readErr = (e as Error).name
    }
    assert.equal(sig!.aborted, true)
    assert.equal(rejected?.name, 'WebrpcStreamFinished')
    assert.equal(readErr, 'AbortError')
  }

  // 16. Server request.signal listener cleanup.
  {
    const req = post('Watch', { key: 'a', count: 2 })
    const base = listeners(req.signal)
    const r = (await serveStreamRpc(baseService, null, req))!
    const reader = r.body!.getReader()
    await reader.read()
    const during = listeners(req.signal) - base
    for (;;) {
      if ((await reader.read()).done) break
    }
    assert.equal(during, 1)
    assert.equal(listeners(req.signal) - base, 0)
  }
  {
    const req = post('Watch', { key: 'a', count: 0 })
    const base = listeners(req.signal)
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        await new Promise<void>((res) => stream.signal.addEventListener('abort', () => res()))
      },
    }
    const r = (await serveStreamRpc(svc, null, req))!
    const reader = r.body!.getReader()
    await reader.read()
    assert.equal(listeners(req.signal) - base, 1)
    await reader.cancel()
    assert.equal(listeners(req.signal) - base, 0)
  }
  {
    const ac = new AbortController()
    const req = post('Pulse', { count: 1 }, { signal: ac.signal })
    const base = listeners(req.signal)
    const svc: StreamServer<null> = { ...baseService, async pulse() { throw new Error('boom') } }
    const r = (await serveStreamRpc(svc, null, req))!
    const reader = r.body!.getReader()
    await reader.read()
    await flush()
    assert.equal(listeners(req.signal) - base, 1)
    ac.abort()
    await flush()
    let readErr = ''
    try {
      await reader.read()
    } catch (e) {
      readErr = (e as Error).name
    }
    assert.equal(readErr, 'AbortError')
    assert.equal(listeners(req.signal) - base, 0)
  }
  {
    const req = post('Pulse', { count: 1 })
    const base = listeners(req.signal)
    const svc: StreamServer<null> = { ...baseService, async pulse() { throw new Error('boom') } }
    const r = (await serveStreamRpc(svc, null, req))!
    await r.text()
    assert.equal(listeners(req.signal) - base, 0)
  }

  // 16b. A stream.signal abort listener that synchronously aborts request.signal during close()
  // must not cause run() to enqueue or close an already-errored controller ("Invalid state").
  for (const shouldThrow of [false, true]) {
    const ac = new AbortController()
    const req = post('Pulse', { count: 1 }, { signal: ac.signal })
    const base = listeners(req.signal)
    const svc: StreamServer<null> = {
      ...baseService,
      async pulse(_c, _q, stream) {
        stream.signal.addEventListener('abort', () => ac.abort(new DOMException('listener abort', 'AbortError')))
        if (shouldThrow) throw new Error('boom')
      },
    }
    const r = (await serveStreamRpc(svc, null, req))!
    let readErr = ''
    try {
      await r.text()
    } catch (e) {
      readErr = (e as Error).name
    }
    assert.equal(readErr, 'AbortError')
    assert.equal(listeners(req.signal) - base, 0)
  }

  // 17. Keep-alive pings with mocked setInterval.
  mock.timers.enable({ apis: ['setInterval'] })
  try {
    const pingCase = async (opt: WebrpcServerOptions | undefined, tickMs: number): Promise<string> => {
      let release!: () => void
      const held: StreamServer<null> = {
        ...baseService,
        pulse: () => new Promise<void>((res) => { release = res }),
      }
      const r = (await serveStreamRpc(held, null, post('Pulse', { count: 1 }), opt))!
      const reader = r.body!.getReader()
      await reader.read() // opening line
      let got = 'nothing'
      const next = reader.read().then((x: ReadableStreamReadResult<Uint8Array>) => {
        got = x.done ? 'done' : JSON.stringify(new TextDecoder().decode(x.value))
      })
      await flush()
      mock.timers.tick(tickMs)
      await flush()
      const seen = got
      release()
      await next
      return `${seen} then ${got}`
    }

    assert.equal(await pingCase(undefined, 9_999), 'nothing then done')
    assert.equal(await pingCase(undefined, 10_000), '"\\n" then "\\n"')
    assert.equal(await pingCase({ streamKeepAliveInterval: 0 }, 10_000), '"\\n" then "\\n"')
    assert.equal(await pingCase({ streamKeepAliveInterval: 50 }, 50), '"\\n" then "\\n"')
    assert.equal(await pingCase({ streamKeepAliveInterval: -1 }, 3_600_000), 'nothing then done')

    // No ping while a line waits to be read.
    const svc: StreamServer<null> = {
      ...baseService,
      async watch(_c, _q, stream) {
        await stream.write({ key: 'k', seq: 1 })
        await stream.write({ key: 'k', seq: 2 })
      },
    }
    const r = (await serveStreamRpc(svc, null, post('Watch', { key: 'k', count: 1 }), { streamKeepAliveInterval: 50 }))!
    const reader = r.body!.getReader()
    await reader.read()
    await flush()
    mock.timers.tick(500)
    await flush()
    let all = ''
    for (;;) {
      const x = await reader.read()
      if (x.done) break
      all += new TextDecoder().decode(x.value)
    }
    assert.equal(all, '{"key":"k","seq":1}\n{"key":"k","seq":2}\n')
  } finally {
    mock.timers.reset()
  }

  console.log('    OK')
}

// The stream client against stub fetches and the in-process server.
const runClientStubTests = async (): Promise<void> => {
  // 18. Client abort wiring and listener cleanup (in-process fetch stub).
  const fetchSignal = async (
    call: (c: tsStreamClient.Stream, sig: AbortSignal) => { abort: () => void },
    how: 'abort()' | 'options.signal',
  ): Promise<boolean | string> => {
    let seen: AbortSignal | null | undefined
    const stub: typeof fetch = async (_input, init) => {
      seen = init?.signal
      return new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode('\n'))
            init?.signal?.addEventListener('abort', () => c.error(init.signal!.reason))
          },
        }),
      )
    }
    const ext = new AbortController()
    const ctl = call(new StreamClient('http://x', stub), ext.signal)
    await flush()
    if (how === 'abort()') ctl.abort()
    else ext.abort()
    await flush()
    return seen ? seen.aborted : 'no signal'
  }

  assert.equal(await fetchSignal((c) => c.nullList({ ...noopCbs }), 'abort()'), true)
  assert.equal(await fetchSignal((c, s) => c.nullList({ ...noopCbs, signal: s }), 'options.signal'), true)
  assert.equal(await fetchSignal((c) => c.watch({ key: 'k', count: 1 }, { ...noopCbs }), 'abort()'), true)
  assert.equal(await fetchSignal((c, s) => c.watch({ key: 'k', count: 1 }, { ...noopCbs, signal: s }), 'options.signal'), true)
  {
    let seen: AbortSignal | null | undefined
    const stub: typeof fetch = async (_i, init) => {
      seen = init?.signal
      return new Response('\n')
    }
    await new StreamClient('http://x', stub).watch({ key: 'k', count: 1 }, { ...noopCbs, signal: AbortSignal.abort() }).closed
    assert.equal(seen?.aborted, true)
  }
  {
    const stub: typeof fetch = async () =>
      new Response('\n{"key":"k","seq":1}\n', { headers: { 'Content-Type': 'application/x-ndjson' } })
    const ext = new AbortController()
    const c = new StreamClient('http://x', stub)
    for (let i = 0; i < 4; i++) {
      await c.watch({ key: 'k', count: 1 }, { ...noopCbs, signal: ext.signal }).closed
    }
    assert.equal(listeners(ext.signal), 0)
  }
  {
    const ext = new AbortController()
    const stubs: (typeof fetch)[] = [
      async () => { throw new TypeError('network down') },
      async () => new Response('\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","status":400}}\n'),
      async () => new Response('{"error":"WebrpcBadRoute","code":-3,"msg":"bad route","status":404}', { status: 404 }),
    ]
    for (const stub of stubs) {
      let errs = 0
      await new StreamClient('http://x', stub).watch(
        { key: 'k', count: 1 },
        { onMessage: () => {}, onError: () => { errs++ }, signal: ext.signal },
      ).closed
      assert.equal(errs, 1)
      assert.equal(listeners(ext.signal), 0)
    }
  }
  {
    const ext = new AbortController()
    let calls = 0
    let second: AbortSignal | null | undefined
    const stub: typeof fetch = async (_i, init) => {
      calls++
      if (calls === 1) {
        return new Response('\n{"webrpcError":{"error":"WebrpcEndpoint","code":0,"msg":"endpoint error","status":400}}\n')
      }
      second = init?.signal
      return new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode('\n'))
            init!.signal!.addEventListener('abort', () => c.error(init!.signal!.reason))
          },
        }),
      )
    }
    let retried: Promise<void> | undefined
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      {
        onMessage: () => {},
        onError: (_e, retry) => { if (calls === 1) retried = (retry as unknown as () => Promise<void>)() },
        signal: ext.signal,
      },
    )
    await ctl.closed
    await flush()
    assert.equal(calls, 2)
    assert.equal(listeners(ext.signal), 1)
    ext.abort()
    await retried
    await flush()
    assert.equal(second?.aborted, true)
    assert.equal(listeners(ext.signal), 0)
  }
  // An abort while the body of an error response is read reaches onError as a WebrpcError
  // that keeps the response's status, whether the abort has a reason of its own or not.
  // A reason that is itself a WebrpcError is still the abort, and can't reconnect.
  for (const reason of [undefined, new Error('stop'), new ClientWebrpcError({ message: 'stop' })]) {
    const stub: typeof fetch = async (_i, init) =>
      new Response(
        new ReadableStream({
          start(c) {
            init!.signal!.addEventListener('abort', () => c.error(init!.signal!.reason))
          },
        }),
        { status: 503 },
      )
    const errs: unknown[] = []
    let reconnect: (() => void) | undefined
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      { onMessage: () => {}, onError: (e, retry) => { errs.push(e); reconnect = retry } },
    )
    await flush()
    ctl.abort(reason)
    await ctl.closed
    assert.equal(errs.length, 1)
    assert.ok(errs[0] instanceof ClientWebrpcError, `expected a WebrpcError, got ${errs[0]}`)
    assert.notEqual(errs[0], reason)
    assert.deepEqual([errs[0].name, errs[0].code, errs[0].status], ['WebrpcClientAborted', -8, 503])
    assert.throws(() => reconnect!(), /Abort signal cannot be used to reconnect/)
  }
  // An AbortError from the body of an error response while the stream is not aborted is a
  // failed read: a WebrpcError with the response's status, and reconnect fetches again.
  {
    let calls = 0
    const stub: typeof fetch = async () => {
      calls++
      if (calls > 1) return new Response('\n')
      const body = new ReadableStream({ start: (c) => c.error(new DOMException('read aborted', 'AbortError')) })
      return new Response(body, { status: 503 })
    }
    const errs: unknown[] = []
    let retried: Promise<void> | undefined
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      {
        onMessage: () => {},
        onError: (e, retry) => {
          errs.push(e)
          retried = (retry as unknown as () => Promise<void>)()
        },
      },
    )
    await ctl.closed
    await retried
    assert.equal(errs.length, 1)
    assert.ok(errs[0] instanceof ClientWebrpcError, `expected a WebrpcError, got ${errs[0]}`)
    assert.deepEqual([errs[0].name, errs[0].code, errs[0].status], ['WebrpcBadResponse', -5, 503])
    assert.equal(calls, 2)
  }
  // onError always gets a WebrpcError, at every stage (#684). watchErrors runs a stream
  // against a stub fetch and collects what onError receives.
  const watchErrors = (stub: typeof fetch) => {
    const errs: unknown[] = []
    const state: { reconnect?: () => unknown } = {}
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      { onMessage: () => {}, onError: (e, retry) => { errs.push(e); state.reconnect = state.reconnect ?? (retry as () => unknown) } },
    )
    return { ctl, errs, state }
  }
  const webrpcError = (e: unknown): [string, number] => {
    assert.ok(e instanceof ClientWebrpcError, `expected a WebrpcError, got ${e}`)
    return [e.name, e.code]
  }
  // A failed fetch is a failed request, and reconnect fetches again.
  {
    let calls = 0
    const { ctl, errs, state } = watchErrors(async () => {
      calls++
      if (calls > 1) return new Response('\n')
      throw new TypeError('network down')
    })
    await ctl.closed
    assert.equal(errs.length, 1)
    assert.deepEqual(webrpcError(errs[0]), ['WebrpcRequestFailed', -1])
    assert.equal((errs[0] as tsStreamClient.WebrpcError).cause, 'fetch(): network down')
    await state.reconnect!()
    assert.equal(calls, 2)
  }
  // An abort before the response headers is the caller's abort, whatever its reason,
  // and can't reconnect.
  for (const reason of [undefined, new Error('stop'), new ClientWebrpcError({ message: 'stop' })]) {
    const { ctl, errs, state } = watchErrors((_i, init) =>
      new Promise((_resolve, reject) => init!.signal!.addEventListener('abort', () => reject(init!.signal!.reason))))
    await flush()
    ctl.abort(reason)
    await ctl.closed
    assert.equal(errs.length, 1)
    assert.notEqual(errs[0], reason)
    assert.deepEqual(webrpcError(errs[0]), ['WebrpcClientAborted', -8])
    assert.throws(() => state.reconnect!(), /Abort signal cannot be used to reconnect/)
  }
  // The same holds for an abort with a reason while an open stream is read.
  for (const reason of [new Error('stop'), new ClientWebrpcError({ message: 'stop' })]) {
    const { ctl, errs, state } = watchErrors(async (_i, init) =>
      new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode('\n'))
            init!.signal!.addEventListener('abort', () => c.error(init!.signal!.reason))
          },
        }),
      ))
    await flush()
    ctl.abort(reason)
    await ctl.closed
    assert.equal(errs.length, 1)
    assert.notEqual(errs[0], reason)
    assert.deepEqual(webrpcError(errs[0]), ['WebrpcClientAborted', -8])
    assert.throws(() => state.reconnect!(), /Abort signal cannot be used to reconnect/)
  }
  // An AbortError while the stream is not aborted is a lost stream: reconnect fetches again.
  {
    let calls = 0
    const { ctl, errs, state } = watchErrors(async () => {
      calls++
      if (calls > 1) return new Response('\n')
      return new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode('\n'))
            c.error(new DOMException('read aborted', 'AbortError'))
          },
        }),
      )
    })
    await ctl.closed
    assert.equal(errs.length, 1)
    assert.deepEqual(webrpcError(errs[0]), ['WebrpcStreamLost', -9])
    await state.reconnect!()
    assert.equal(calls, 2)
  }
  // Synchronous throw in fetch or JsonEncode must not leak the caller's abort listener.
  {
    const ext = new AbortController()
    // A fetch that throws synchronously is a failed request: it reaches onError, like a rejected fetch.
    const throwingFetch: typeof fetch = () => { throw new Error('sync fetch throw') }
    const errs: unknown[] = []
    await new StreamClient('http://x', throwingFetch).watch(
      { key: 'k', count: 1 },
      { onMessage: () => {}, onError: (e) => { errs.push(e) }, signal: ext.signal },
    ).closed
    assert.equal(errs.length, 1)
    assert.ok(errs[0] instanceof ClientWebrpcError, `expected a WebrpcError, got ${errs[0]}`)
    assert.deepEqual([errs[0].name, errs[0].cause], ['WebrpcRequestFailed', 'fetch(): sync fetch throw'])
    assert.equal(listeners(ext.signal), 0)

    const cyclic: any = { key: 'k', count: 1 }
    cyclic.self = cyclic
    const neverFetch: typeof fetch = async () => new Response('\n')
    assert.throws(() => new StreamClient('http://x', neverFetch).watch(cyclic, { ...noopCbs, signal: ext.signal }), TypeError)
    assert.equal(listeners(ext.signal), 0)
  }

  // 19. End-to-end in-process abort matrix.
  for (const how of ['abort()', 'options.signal'] as const) {
    for (const m of ['nullList', 'pulse'] as const) {
      let serverAborted = false
      const wait = async (_c: null, _q: unknown, stream: WebrpcStreamWriter<any>) => {
        await new Promise<void>((res) => stream.signal.addEventListener('abort', () => { serverAborted = true; res() }))
      }
      const svc: StreamServer<null> = { ...baseService, pulse: wait, nullList: wait }
      const f: typeof fetch = async (input, init) => (await serveStreamRpc(svc, null, new Request(input as string, init)))!
      const ext = new AbortController()
      const c = new StreamClient('http://x', f)
      const opts = { ...noopCbs, signal: how === 'options.signal' ? ext.signal : undefined }
      const ctl = m === 'nullList' ? c.nullList(opts) : c.pulse({ count: 1 }, opts)
      await new Promise((res) => setTimeout(res, 20))
      if (how === 'abort()') ctl.abort()
      else ext.abort()
      await new Promise((res) => setTimeout(res, 20))
      assert.equal(serverAborted, true, `in-process ${m} via ${how}`)
    }
  }
}

const startNodeServer = async (
  svc: StreamServer<null>,
  options?: WebrpcServerOptions,
): Promise<{ server: http.Server; url: string }> => {
  const server = http.createServer(async (req, res) => {
    const headers = new Headers()
    for (const [k, v] of Object.entries(req.headers)) {
      if (Array.isArray(v)) {
        for (const item of v) headers.append(k, item)
      } else if (v !== undefined) {
        headers.set(k, v)
      }
    }
    const method = req.method || 'GET'
    const init: RequestInit & { duplex?: 'half' } = { method, headers }
    if (method !== 'GET' && method !== 'HEAD' && method !== 'DELETE') {
      init.body = Readable.toWeb(req) as unknown as BodyInit
      init.duplex = 'half'
    }
    const request = new Request(`http://${req.headers.host || '127.0.0.1'}${req.url || '/'}`, init)
    const response = (await serveStreamRpc(svc, null, request, options)) ?? new Response('Not Found\n', { status: 404 })
    const outHeaders: Record<string, string> = {}
    response.headers.forEach((v: string, k: string) => { outHeaders[k] = v })
    res.writeHead(response.status, outHeaders)
    if (!response.body) {
      res.end()
      return
    }
    await pipeline(Readable.fromWeb(response.body as unknown as import('node:stream/web').ReadableStream), res).catch(() => {})
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const port = (server.address() as AddressInfo).port
  return { server, url: `http://127.0.0.1:${port}` }
}

const runExec = (cmd: string, args: string[]): Promise<void> =>
  new Promise((resolve, reject) => {
    const child = spawn(cmd, args, { stdio: 'inherit' })
    child.on('error', reject)
    child.on('exit', (code) => {
      if (code === 0) resolve()
      else reject(new Error(`${cmd} ${args.join(' ')} exited with code ${code}`))
    })
  })

const exerciseStreamClient = async (url: string): Promise<void> => {
  const client = new StreamClient(url, fetch)

  // Watch (succinct)
  {
    const got: WatchResponse[] = []
    let closed = false
    await client.watch(
      { key: 'alpha', count: 2 },
      {
        onMessage: (m) => got.push(m),
        onError: (e) => { throw e },
        onClose: () => { closed = true },
      },
    ).closed
    assert.deepEqual(got, [{ key: 'alpha', seq: 1 }, { key: 'alpha', seq: 2 }])
    assert.equal(closed, true)
  }

  // Countdown (multi-output)
  {
    const got: { n: number; at: string }[] = []
    await client.countdown(
      { from: 3 },
      {
        onMessage: (m) => got.push(m),
        onError: (e) => { throw e },
      },
    ).closed
    assert.equal(got.length, 3)
    assert.deepEqual(got.map((x) => x.n), [3, 2, 1])
  }

  // CountdownFail (mid-stream error)
  {
    const got: number[] = []
    let err: tsStreamClient.WebrpcError | undefined
    await client.countdownFail(
      { from: 5 },
      {
        onMessage: (m) => got.push(m.n),
        onError: (e) => { err = e },
      },
    ).closed
    assert.deepEqual(got, [5])
    assert.ok(err, 'expected CountdownFailed error')
    assert.equal(err.code, 1000)
    assert.equal(err.cause, 'failed after 5')
  }

  // FailImmediately (error before first item)
  {
    let err: tsStreamClient.WebrpcError | undefined
    await client.failImmediately({
      onMessage: () => { assert.fail('unexpected message') },
      onError: (e) => { err = e },
    }).closed
    assert.ok(err, 'expected ImmediateFail error')
    assert.equal(err.code, 1001)
    assert.equal(err.cause, 'failed before first item')
  }

  // Pulse (empty output)
  {
    let count = 0
    await client.pulse(
      { count: 3 },
      {
        onMessage: () => { count++ },
        onError: (e) => { throw e },
      },
    ).closed
    assert.equal(count, 3)
  }

  // NullList (zero-input method)
  {
    const got: string[][] = []
    await client.nullList({
      onMessage: (m) => got.push(m.items ?? []),
      onError: (e) => { throw e },
    }).closed
    assert.deepEqual(got, [[], ['a', 'b']])
  }
}

// httpAbortMatrix checks that aborting a stream, by abort() or by the caller's
// signal, aborts the JavaScript server's handler over HTTP.
const httpAbortMatrix = async (): Promise<void> => {
  for (const how of ['abort()', 'options.signal'] as const) {
    for (const m of ['nullList', 'pulse'] as const) {
      let serverAborted = false
      let markAborted!: () => void
      const abortedPromise = new Promise<void>((res) => { markAborted = res })
      const wait = async (_c: null, _q: unknown, stream: WebrpcStreamWriter<any>) => {
        stream.signal.addEventListener('abort', () => {
          serverAborted = true
          markAborted()
        })
        await stream.write(m === 'nullList' ? { items: [] } : {})
        await abortedPromise
      }
      const svc: StreamServer<null> = { ...baseService, pulse: wait, nullList: wait }
      const { server: srv, url: srvUrl } = await startNodeServer(svc)
      try {
        const ext = new AbortController()
        const client = new StreamClient(srvUrl, fetch)
        let firstSettled = false
        let gotFirst!: () => void
        let failFirst!: (err: Error) => void
        const firstMsg = new Promise<void>((res, rej) => {
          gotFirst = () => { if (!firstSettled) { firstSettled = true; res() } }
          failFirst = (err) => { if (!firstSettled) { firstSettled = true; rej(err) } }
        })
        const opts = {
          onMessage: () => { gotFirst() },
          onError: (err: unknown) => { failFirst(new Error(`early stream error before first message: ${err}`)) },
          onClose: () => { failFirst(new Error('stream closed before first message')) },
          signal: how === 'options.signal' ? ext.signal : undefined,
        }
        const ctl = m === 'nullList' ? client.nullList(opts) : client.pulse({ count: 1 }, opts)
        await Promise.race([
          firstMsg,
          new Promise<void>((_, rej) => setTimeout(() => rej(new Error(`first message timeout: ${m} via ${how}`)), 3000)),
        ])
        if (how === 'abort()') ctl.abort()
        else ext.abort()
        await Promise.race([
          abortedPromise,
          new Promise<void>((_, rej) => setTimeout(() => rej(new Error(`HTTP abort timeout: ${m} via ${how}`)), 3000)),
        ])
        assert.equal(serverAborted, true)
      } finally {
        srv.closeAllConnections()
        await new Promise<void>((res) => srv.close(() => res()))
      }
    }
  }
}

const waitForPort = async (url: string, child: ChildProcess, timeoutMs = 5000): Promise<void> => {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      throw new Error(`server exited early with code ${child.exitCode}`)
    }
    try {
      await fetch(url)
      return
    } catch {
      await new Promise((r) => setTimeout(r, 50))
    }
  }
  throw new Error(`server at ${url} did not become ready within ${timeoutMs}ms`)
}

// Edge cases of a client's read loop: bad lines, aborts from a callback, a body
// that is cut off, locked or silent. Both clients run them.
const runClientEdgeTests = async (): Promise<void> => {
  const realSetTimeout = globalThis.setTimeout
  const watchStub = (stub: typeof fetch) => {
    const errs: tsStreamClient.WebrpcError[] = []
    const got: unknown[] = []
    let closed = false
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      { onMessage: (m) => { got.push(m) }, onError: (e) => { errs.push(e) }, onClose: () => { closed = true } },
    )
    return { ctl, errs, got, isClosed: () => closed }
  }
  // A line that is not JSON, or not a JSON object, ends the stream with a bad response.
  for (const [bad, cause] of [['not json', /^JSON\.parse\(\): .*stream line: not json$/], ['5', /expected a JSON object/], ['null', /expected a JSON object/]] as const) {
    const { ctl, errs, got, isClosed } = watchStub(async () => new Response(`\n{"key":"k","seq":1}\n${bad}\n{"key":"k","seq":2}\n`))
    await ctl.closed
    assert.deepEqual(got, [{ key: 'k', seq: 1 }], bad)
    assert.equal(errs.length, 1, bad)
    assert.deepEqual([errs[0]!.name, errs[0]!.code, errs[0]!.status], ['WebrpcBadResponse', -5, 200])
    assert.match(String(errs[0]!.cause), cause)
    assert.equal(isClosed(), false)
  }
  // An error the server sent is reported as it is, also when it is named AbortError and
  // the stream is aborted while its body is read. Only the abort reason itself, or an
  // AbortError that is no WebrpcError, is the stream's abort.
  {
    const ext = new AbortController()
    const errs: unknown[] = []
    const sent = '{"error":"AbortError","code":1234,"msg":"server says abort","status":409}'
    await new StreamClient('http://x', async () =>
      new Response(
        new ReadableStream({
          pull(c) {
            ext.abort()
            c.enqueue(new TextEncoder().encode(sent))
            c.close()
          },
        }),
        { status: 409 },
      )).watch({ key: 'k', count: 1 }, { onMessage: () => {}, onError: (e) => { errs.push(e) }, signal: ext.signal }).closed
    assert.equal(ext.signal.aborted, true)
    assert.equal(errs.length, 1)
    assert.ok(errs[0] instanceof ClientWebrpcError, `expected a WebrpcError, got ${errs[0]}`)
    assert.deepEqual([errs[0].name, errs[0].code, errs[0].status, errs[0].message], ['AbortError', 1234, 409, 'server says abort'])
  }
  // onMessage that aborts the stream gets no more of the lines already read, and the
  // abort is reported once, never as a close.
  {
    const got: unknown[] = []
    const errs: tsStreamClient.WebrpcError[] = []
    let closed = false
    const ctl = new StreamClient('http://x', async () => new Response('{"key":"k","seq":1}\n{"key":"k","seq":2}\n')).watch(
      { key: 'k', count: 1 },
      { onMessage: (m) => { got.push(m); ctl.abort() }, onError: (e) => { errs.push(e) }, onClose: () => { closed = true } },
    )
    await ctl.closed
    assert.deepEqual(got, [{ key: 'k', seq: 1 }])
    assert.equal(errs.length, 1)
    assert.deepEqual([errs[0]!.name, errs[0]!.code], ['WebrpcClientAborted', -8])
    assert.equal(closed, false)
  }
  // onOpen that aborts the stream: a message already in the body is not delivered, and
  // the abort is reported once, never as a close. The same with an empty, finished body.
  for (const body of ['{"key":"k","seq":1}\n', '']) {
    const got: unknown[] = []
    const errs: tsStreamClient.WebrpcError[] = []
    let closed = false
    const ctl = new StreamClient('http://x', async () => new Response(body)).watch(
      { key: 'k', count: 1 },
      { onOpen: () => { ctl.abort() }, onMessage: (m) => { got.push(m) }, onError: (e) => { errs.push(e) }, onClose: () => { closed = true } },
    )
    await ctl.closed
    assert.deepEqual(got, [], JSON.stringify(body))
    assert.equal(errs.length, 1, JSON.stringify(body))
    assert.deepEqual([errs[0]!.name, errs[0]!.code], ['WebrpcClientAborted', -8])
    assert.equal(closed, false, JSON.stringify(body))
  }
  // An abort while a read is pending does not always fail the read. What the read
  // returns is not delivered then, and the end of the body is not a close.
  for (const line of ['{"key":"k","seq":1}\n', '']) {
    const got: unknown[] = []
    const errs: tsStreamClient.WebrpcError[] = []
    let closed = false
    // With highWaterMark 0, pull runs only once the client reads.
    const stub: typeof fetch = async () => new Response(new ReadableStream({
      pull(c) {
        ctl.abort()
        if (line) c.enqueue(new TextEncoder().encode(line))
        c.close()
      },
    }, { highWaterMark: 0 }))
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      { onMessage: (m) => { got.push(m) }, onError: (e) => { errs.push(e) }, onClose: () => { closed = true } },
    )
    await ctl.closed
    assert.deepEqual(got, [], JSON.stringify(line))
    assert.equal(errs.length, 1, JSON.stringify(line))
    assert.deepEqual([errs[0]!.name, errs[0]!.code], ['WebrpcClientAborted', -8])
    assert.equal(closed, false, JSON.stringify(line))
  }
  // A response whose body is locked can't be read: a bad response, before onOpen, and
  // reconnect fetches again.
  {
    let calls = 0
    let opened = 0
    const errs: tsStreamClient.WebrpcError[] = []
    let closed = false
    let retried: Promise<void> | undefined
    await new StreamClient('http://x', async () => {
      calls++
      const res = new Response('\n')
      if (calls === 1) res.body!.getReader()
      return res
    }).watch(
      { key: 'k', count: 1 },
      {
        onOpen: () => { opened++ },
        onMessage: () => {},
        onError: (e, retry) => { errs.push(e); retried ??= (retry as unknown as () => Promise<void>)() },
        onClose: () => { closed = true },
      },
    ).closed
    await retried
    assert.equal(errs.length, 1)
    assert.deepEqual([errs[0]!.name, errs[0]!.code, errs[0]!.status], ['WebrpcBadResponse', -5, 200])
    assert.match(String(errs[0]!.cause), /^res\.body\.getReader\(\): /)
    // The reconnected stream opens and ends cleanly.
    assert.deepEqual([calls, opened, closed], [2, 1, true])
  }
  // A body that ends mid-line was cut off: the stream is lost, not closed, and
  // reconnect fetches again.
  for (const tail of ['{"key":"k","se', '{"key":"k","seq":2}']) {
    let calls = 0
    const got: unknown[] = []
    const errs: tsStreamClient.WebrpcError[] = []
    let closed = false
    let retried: Promise<void> | undefined
    await new StreamClient('http://x', async () => {
      calls++
      return new Response(calls > 1 ? '\n' : `{"key":"k","seq":1}\n${tail}`)
    }).watch(
      { key: 'k', count: 1 },
      {
        onMessage: (m) => { got.push(m) },
        onError: (e, retry) => { errs.push(e); retried ??= (retry as unknown as () => Promise<void>)() },
        onClose: () => { closed = true },
      },
    ).closed
    await retried
    assert.deepEqual(got, [{ key: 'k', seq: 1 }], tail)
    assert.equal(errs.length, 1, tail)
    // The cause has the size of the partial line, never its text.
    assert.deepEqual([errs[0]!.name, errs[0]!.code, errs[0]!.cause], ['WebrpcStreamLost', -9, `reader.read(): stream ended mid-line, after ${tail.length} bytes of a line`])
    assert.equal(calls, 2, tail)
    // The reconnected stream ends cleanly.
    assert.equal(closed, true, tail)
  }
  // A callback that throws, onOpen or onMessage, rejects closed with its error, and the
  // response body is cancelled.
  for (const callback of ['onOpen', 'onMessage'] as const) {
    let cancelled = false
    const stub: typeof fetch = async () => new Response(new ReadableStream({
      start(c) { c.enqueue(new TextEncoder().encode('{"key":"k","seq":1}\n')) },
      cancel() { cancelled = true },
    }))
    const boom = new Error('boom')
    const ctl = new StreamClient('http://x', stub).watch({ key: 'k', count: 1 }, { onMessage: () => {}, onError: () => {}, [callback]: () => { throw boom } })
    await assert.rejects(ctl.closed, (e) => e === boom, callback)
    await flush()
    assert.equal(cancelled, true, callback)
  }
  // A stream silent for the keep-alive interval plus a second is lost: the body is
  // cancelled, and reconnect fetches again.
  mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 0 })
  try {
    let cancelled = false
    let calls = 0
    const { ctl, errs } = watchStub(async () => {
      calls++
      return new Response(new ReadableStream({
        start(c) { c.enqueue(new TextEncoder().encode('\n')) },
        cancel() { cancelled = true },
      }))
    })
    await flush()
    mock.timers.tick(10_999)
    await flush()
    assert.equal(errs.length, 0, 'a stream silent for less than the idle timeout is still open')
    mock.timers.tick(1)
    await Promise.race([
      ctl.closed,
      new Promise((_, rej) => realSetTimeout(() => rej(new Error('the idle timeout did not end the stream')), 2000)),
    ])
    assert.equal(cancelled, true)
    assert.equal(errs.length, 1)
    assert.deepEqual([errs[0]!.name, errs[0]!.code, errs[0]!.cause], ['WebrpcStreamLost', -9, 'reader.read(): Timeout, no data or heartbeat received'])
    assert.equal(calls, 1)
  } finally {
    mock.timers.reset()
  }
  // The timeout does not depend on the wall clock: a clock set back an hour while the
  // stream is open, as a time sync can do, does not delay it.
  mock.timers.enable({ apis: ['setTimeout'] })
  const realNow = Date.now
  try {
    let wall = 3_600_000
    Date.now = () => wall
    const { ctl, errs } = watchStub(async () => new Response(new ReadableStream<Uint8Array>({ start(c) { c.enqueue(new TextEncoder().encode('\n')) } })))
    await flush()
    wall = 0
    mock.timers.tick(11_000)
    await Promise.race([
      ctl.closed,
      new Promise((_, rej) => realSetTimeout(() => rej(new Error('a clock set back delayed the idle timeout')), 2000)),
    ])
    assert.equal(errs.length, 1)
    assert.deepEqual([errs[0]!.name, errs[0]!.cause], ['WebrpcStreamLost', 'reader.read(): Timeout, no data or heartbeat received'])
  } finally {
    Date.now = realNow
    mock.timers.reset()
  }
  // The timeout counts from the last read, whenever that was: a keep-alive after 6s
  // of an open stream, then silence, is a lost stream 11s later, at 17s.
  mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 0 })
  try {
    let body!: ReadableStreamDefaultController<Uint8Array>
    const { ctl, errs } = watchStub(async () => new Response(new ReadableStream<Uint8Array>({ start(c) { body = c } })))
    await flush()
    mock.timers.tick(6_000)
    body.enqueue(new TextEncoder().encode('\n'))
    await flush()
    mock.timers.tick(10_999)
    await flush()
    assert.equal(errs.length, 0, 'the stream is silent for less than the idle timeout')
    mock.timers.tick(1)
    await Promise.race([
      ctl.closed,
      new Promise((_, rej) => realSetTimeout(() => rej(new Error('the idle timeout did not end the stream on time')), 2000)),
    ])
    assert.equal(errs.length, 1)
    assert.deepEqual([errs[0]!.name, errs[0]!.cause], ['WebrpcStreamLost', 'reader.read(): Timeout, no data or heartbeat received'])
  } finally {
    mock.timers.reset()
  }
  // The idle clock starts after onOpen returns: a slow onOpen doesn't count as silence.
  mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 0 })
  try {
    let cancelled = false
    const errs: tsStreamClient.WebrpcError[] = []
    const stub: typeof fetch = async (_i, init) => new Response(new ReadableStream({
      start(c) { init!.signal!.addEventListener('abort', () => c.error(init!.signal!.reason)) },
      cancel() { cancelled = true },
    }))
    const ctl = new StreamClient('http://x', stub).watch(
      { key: 'k', count: 1 },
      { onMessage: () => {}, onError: (e) => { errs.push(e) }, onOpen: () => { mock.timers.setTime(12_000) } },
    )
    await flush()
    mock.timers.tick(10_999)
    await flush()
    assert.equal(errs.length, 0, 'a slow onOpen must not trip the idle timeout')
    assert.equal(cancelled, false)
    ctl.abort()
    await ctl.closed
  } finally {
    mock.timers.reset()
  }
}

const main = async (): Promise<void> => {
  await runInProcessTests()
  console.log('==> TypeScript client streaming (in-process)')
  await runClientStubTests()
  await runClientEdgeTests()
  console.log('    OK')

  const webrpcTestBin = path.resolve(__dirname, '../../bin/webrpc-test')

  // Leg 2: Go client -> JavaScript server (webrpc-test -client -stream)
  console.log('==> Go client -> JavaScript server (stream)')
  {
    const { server, url } = await startNodeServer(baseService)
    try {
      await runExec(webrpcTestBin, ['-client', '-stream', `-url=${url}`])
    } finally {
      server.closeAllConnections()
      await new Promise<void>((res) => server.close(() => res()))
    }
    console.log('    OK')
  }

  // Leg 3: TypeScript client -> JavaScript server (HTTP + abort matrix)
  console.log('==> TypeScript client -> JavaScript server (stream + HTTP abort matrix)')
  {
    const { server, url } = await startNodeServer(baseService)
    try {
      await exerciseStreamClient(url)
    } finally {
      server.closeAllConnections()
      await new Promise<void>((res) => server.close(() => res()))
    }

    await httpAbortMatrix()
    console.log('    OK')
  }

  // The JavaScript client runs the same client tests.
  useClient(jsStreamClient)
  console.log('==> JavaScript client streaming (in-process)')
  await runClientStubTests()
  await runClientEdgeTests()
  console.log('    OK')

  console.log('==> JavaScript client -> Go server (stream)')
  {
    const port = 14351
    const url = `http://127.0.0.1:${port}`
    const goServer = spawn(webrpcTestBin, ['-server', '-stream', `-port=${port}`, '-timeout=30s'], { stdio: 'inherit' })
    try {
      await waitForPort(url, goServer)
      await exerciseStreamClient(url)
    } finally {
      goServer.kill()
    }
    console.log('    OK')
  }

  console.log('==> JavaScript client -> JavaScript server (stream + HTTP abort matrix)')
  {
    const { server, url } = await startNodeServer(baseService)
    try {
      await exerciseStreamClient(url)
    } finally {
      server.closeAllConnections()
      await new Promise<void>((res) => server.close(() => res()))
    }
    await httpAbortMatrix()
    console.log('    OK')
  }
  useClient(tsStreamClient)

  console.log('All JavaScript server stream interop tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
