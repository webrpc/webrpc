import assert from 'node:assert/strict'
import { IncomingMessage } from 'node:http'
import { Socket } from 'node:net'
import { toWebRequest } from '../../_examples/node-ts/server/helpers'
import { serveHttpApiRpc, WebrpcClientAbortedError, withStatus, type HttpApiServer } from './http.gen'
// @ts-expect-error generated JS server has no declaration file
import { serveAlphaRpc, WebrpcClientAbortedError as JsClientAbortedError } from './jsserver.gen.mjs'

const service: HttpApiServer = {
  async ping() { return {} },
  async status(_ctx, { code }) { return withStatus(code, {}) },
  async upload(_ctx, { data, files }) { return { size: data.size + (files?.length ?? 0) } },
  async uploadNested(_ctx, { doc }) { return { size: doc?.data.size ?? 0 } },
  async download(_ctx, { code }) { return withStatus(code, new File(['hello'], 'hello.txt')) },
}
const json = { 'Content-Type': 'application/json' }
const call = async (path: string, init: RequestInit & { duplex?: 'half' }, opts?: { maxBodySize?: number; maxUploadSize?: number }) => {
  const req = new Request('http://localhost/rpc/' + path, { method: 'POST', ...init })
  const res = await serveHttpApiRpc(service, null, req, opts)
  assert.ok(res)
  return res
}

async function main() {
  for (const [rpc, method, serve, AbortedError] of [
    ['HttpApi', 'Ping', (req: Request) => serveHttpApiRpc(service, null, req), WebrpcClientAbortedError],
    ['Alpha', 'Respond', (req: Request): Promise<Response | null> => serveAlphaRpc({ respond: async () => ({}) }, null, req), JsClientAbortedError],
  ] as const) {
    for (const body of ['{}', '']) {
      const headers = new Headers(json)
      if (body === '') headers.set('Content-Length', '0')
      const req = new Request(`http://localhost/rpc/${rpc}/${method}`, { method: 'POST', headers, body })
      // Middleware read the entire stream, then released its lock.
      const reader = req.body!.getReader()
      while (!(await reader.read()).done) { /* drain */ }
      reader.releaseLock()
      const res = await serve(req)
      assert.equal(res?.status, 400, `${rpc}: consumed body`)
      assert.equal((await res.json()).error, 'WebrpcBadRequest')
    }

    // A body of unknown length that turns out empty, as a host that passes a stream
    // for every POST sends it, may omit the Content-Type; a non-empty one may not.
    const unknownLength = (chunks: string[]) => serve(new Request(`http://localhost/rpc/${rpc}/${method}`, {
      method: 'POST',
      body: new ReadableStream({ start(c) { for (const chunk of chunks) c.enqueue(new TextEncoder().encode(chunk)); c.close() } }),
      duplex: 'half',
    } as RequestInit))
    assert.equal((await unknownLength([]))?.status, 200, `${rpc}: empty body of unknown length`)
    assert.equal((await unknownLength(['']))?.status, 200, `${rpc}: an empty chunk is no byte`)
    const typed = await unknownLength(['{}'])
    assert.equal(typed?.status, 400, `${rpc}: a non-empty body still needs application/json`)
    assert.match((await typed!.json()).cause, /unsupported Content-Type/)
    // A client that goes away while that body is probed settles the call as
    // aborted (499), also when the body stream never ends; the body is cancelled.
    {
      const ac = new AbortController()
      let cancelled = false
      const stalled = new ReadableStream<Uint8Array>({ pull: () => new Promise(() => {}), cancel: () => { cancelled = true } })
      const pending = serve(new Request(`http://localhost/rpc/${rpc}/${method}`, { method: 'POST', body: stalled, signal: ac.signal, duplex: 'half' } as RequestInit))
      await new Promise((r) => setTimeout(r, 10))
      ac.abort()
      let timer: ReturnType<typeof setTimeout> | undefined
      const hang = new Promise((_, reject) => (timer = setTimeout(() => reject(new Error(`${rpc}: an aborted empty-body probe hangs`)), 2000)))
      const res = (await Promise.race([pending, hang])) as Response
      clearTimeout(timer)
      assert.equal(res.status, 499, `${rpc}: aborted probe`)
      assert.equal((await res.json()).cause, 'request aborted while reading the body')
      assert.equal(cancelled, true, `${rpc}: aborted probe cancels the body`)
    }
    // An already-aborted request settles as aborted (499), also without a body:
    // none at all, or Content-Length: 0.
    for (const [label, init] of [
      ['bodyless', {}],
      ['Content-Length: 0', { headers: { 'Content-Length': '0' }, body: '' }],
    ] as const) {
      const res = (await serve(new Request(`http://localhost/rpc/${rpc}/${method}`, { method: 'POST', ...init, signal: AbortSignal.abort() })))!
      assert.equal(res.status, 499, `${rpc}: ${label}, already aborted`)
      assert.equal((await res.json()).cause, 'request aborted while reading the body')
    }
    // A host whose body cancel aborts the request (some Node adapters do) keeps
    // the server's own error: the probe's cancel doesn't turn the 400 into a 499.
    {
      const ac = new AbortController()
      const body = new ReadableStream<Uint8Array>({ start: (c) => c.enqueue(new TextEncoder().encode('{}')), cancel: () => ac.abort() })
      const req = new Request(`http://localhost/rpc/${rpc}/${method}`, { method: 'POST', body, signal: ac.signal, duplex: 'half' } as RequestInit)
      const res = (await serve(req))!
      assert.equal(res.status, 400, `${rpc}: probe, a cancel that aborts keeps the 400`)
      assert.match((await res.json()).cause, /unsupported Content-Type/)
      assert.equal(req.signal.aborted, true, `${rpc}: probe, the cancel aborted the request`)
    }
    // A host listener on request.signal, registered before the call, that closes
    // or errors the body on abort doesn't win: the call still settles as aborted.
    for (const end of ['close', 'error'] as const) {
      const ac = new AbortController()
      let ctl!: ReadableStreamDefaultController<Uint8Array>
      const body = new ReadableStream<Uint8Array>({ start: (c) => { ctl = c } })
      const req = new Request(`http://localhost/rpc/${rpc}/${method}`, { method: 'POST', body, signal: ac.signal, duplex: 'half' } as RequestInit)
      req.signal.addEventListener('abort', () => (end === 'close' ? ctl.close() : ctl.error(new Error('host ended the body'))))
      const pending = serve(req)
      await new Promise((r) => setTimeout(r, 10))
      ac.abort()
      const res = (await pending)!
      assert.equal(res.status, 499, `${rpc}: probe, host ${end}s the body on abort`)
      assert.equal((await res.json()).cause, 'request aborted while reading the body')
    }

    const interrupted = (reason: Error) => serve(new Request(`http://localhost/rpc/${rpc}/Upload`, {
      method: 'POST', headers: { 'Content-Type': 'multipart/form-data; boundary=test' },
      body: new ReadableStream({ pull(controller) { controller.error(reason) } }),
      duplex: 'half',
    } as RequestInit))
    const res = await interrupted(new Error('upload interrupted'))
    assert.equal(res?.status, 400, `${rpc}: interrupted upload`)
    const error = await res.json()
    assert.equal(error.error, 'WebrpcBadRequest')
    assert.match(error.cause, /upload interrupted/)

    const aborted = await interrupted(new AbortedError({ cause: 'client disconnected' }))
    assert.equal(aborted?.status, 499, `${rpc}: aborted upload`)
    assert.deepEqual(await aborted.json(), {
      error: 'WebrpcClientAborted', code: -8, msg: 'request aborted by client', status: 499, cause: 'client disconnected',
    })
  }

  const payload = '{"code":201}'
  const chunks = (body: string) => new ReadableStream<Uint8Array>({
    start(controller) {
      const bytes = new TextEncoder().encode(body)
      controller.enqueue(bytes.subarray(0, 1))
      controller.enqueue(bytes.subarray(1))
      controller.close()
    },
  })
  for (const [path, body] of [['status', payload], ['HttpApi/Ping', '{}']] as const) {
    const limit = body.length
    const ok = await call(path, { headers: json, body }, { maxBodySize: limit })
    assert.ok(ok.ok)
    const oversized = await call(path, { headers: json, body: chunks(body), duplex: 'half' }, { maxBodySize: limit - 1 })
    assert.equal(oversized.status, 413, path)
    assert.equal((await oversized.json()).error, 'WebrpcBadRequest')
  }
  // A client that goes away while the body is read aborts request.signal: the
  // call settles as aborted (499), also when the body stream itself never ends,
  // and the stalled body is cancelled.
  for (const [method, headers] of [['Ping', json], ['Upload', { 'Content-Type': 'multipart/form-data; boundary=x' }]] as const) {
    const ac = new AbortController()
    let cancelled = false
    const stalled = new ReadableStream<Uint8Array>({
      start: (c) => c.enqueue(new TextEncoder().encode('{"n":')),
      pull: () => new Promise(() => {}),
      cancel: () => { cancelled = true },
    })
    const pending = serveHttpApiRpc(service, null, new Request(`http://localhost/rpc/HttpApi/${method}`, { method: 'POST', headers, body: stalled, signal: ac.signal, duplex: 'half' } as RequestInit))
    await new Promise((r) => setTimeout(r, 10))
    ac.abort()
    let timer: ReturnType<typeof setTimeout> | undefined
    const hang = new Promise((_, reject) => (timer = setTimeout(() => reject(new Error(`${method}: an aborted body read hangs`)), 2000)))
    const res = (await Promise.race([pending, hang])) as Response
    clearTimeout(timer)
    assert.equal(res.status, 499, method)
    assert.deepEqual(await res.json(), { error: 'WebrpcClientAborted', code: -8, msg: 'request aborted by client', status: 499, cause: 'request aborted while reading the body' }, method)
    assert.equal(cancelled, true, method)
  }
  // A host listener on request.signal, registered before the call, that closes
  // or errors the body on abort doesn't win: the call still settles as aborted.
  for (const end of ['close', 'error'] as const) {
    const ac = new AbortController()
    let ctl!: ReadableStreamDefaultController<Uint8Array>
    const body = new ReadableStream<Uint8Array>({ start: (c) => { ctl = c; c.enqueue(new TextEncoder().encode('{"n":')) } })
    const req = new Request('http://localhost/rpc/HttpApi/Ping', { method: 'POST', headers: json, body, signal: ac.signal, duplex: 'half' } as RequestInit)
    req.signal.addEventListener('abort', () => (end === 'close' ? ctl.close() : ctl.error(new Error('host ended the body'))))
    const pending = serveHttpApiRpc(service, null, req)
    await new Promise((r) => setTimeout(r, 10))
    ac.abort()
    const res = (await pending)!
    assert.equal(res.status, 499, `host ${end}s the body on abort`)
    assert.equal((await res.json()).cause, 'request aborted while reading the body')
  }
  // A host whose body cancel aborts the request (some Node adapters do) keeps the
  // server's own error: the size limit's cancel doesn't turn the 413 into a 499.
  {
    const ac = new AbortController()
    const body = new ReadableStream<Uint8Array>({ pull: (c) => c.enqueue(new Uint8Array(64).fill(32)), cancel: () => ac.abort() }, { highWaterMark: 0 })
    const req = new Request('http://localhost/rpc/HttpApi/Ping', { method: 'POST', headers: json, body, signal: ac.signal, duplex: 'half' } as RequestInit)
    const res = (await serveHttpApiRpc(service, null, req, { maxBodySize: 100 }))!
    assert.equal(res.status, 413, 'a cancel that aborts keeps the 413')
    assert.equal(req.signal.aborted, true, 'the cancel aborted the request')
  }
  // Already aborted before the read: the body isn't read.
  const gone = await call('HttpApi/Ping', { headers: json, body: chunks('{}'), signal: AbortSignal.abort(), duplex: 'half' })
  assert.equal(gone.status, 499)

  let pulls = 0
  const unread = () => new ReadableStream<Uint8Array>({
    pull(controller) { pulls++; controller.close() },
  }, { highWaterMark: 0 })
  // An empty body of unknown length may omit the Content-Type (Hono's Node adapter
  // passes a stream for every POST): it is read only to find its end.
  const emptyUntyped = await call('HttpApi/Ping', { body: unread(), duplex: 'half' })
  assert.equal(emptyUntyped.status, 200)
  assert.equal(pulls, 1)
  pulls = 0
  const declared = await call('HttpApi/Ping', { headers: { ...json, 'Content-Length': '102401' }, body: unread(), duplex: 'half' })
  assert.equal(declared.status, 413)
  assert.equal(pulls, 0)

  for (const code of [203, 204, 205, 304]) {
    for (const path of ['status', 'HttpApi/Download']) {
      const res = await call(path, { headers: json, body: JSON.stringify({ code }) })
      assert.equal(res.status, code)
      if (code === 203) {
        assert.equal(await res.text(), path === 'status' ? '{}' : 'hello')
      } else {
        assert.equal(res.body, null)
        assert.equal(res.headers.has('Content-Type'), false)
      }
    }
  }

  const upload = (add?: (f: FormData) => void, maxUploadSize?: number) => {
    const form = new FormData()
    form.append('data', new Blob(['hi']))
    add?.(form)
    return call('HttpApi/Upload', { body: form }, maxUploadSize === undefined ? {} : { maxUploadSize })
  }
  assert.deepEqual(await (await upload(f => f.append('files', new Blob(['one'])))).json(), { size: 3 })
  assert.equal((await upload(undefined, 1)).status, 413)
  for (const add of [
    (f: FormData) => f.append('data', new Blob(['duplicate'])),
    (f: FormData) => f.set('data', 'text'),
    (f: FormData) => f.append('files', 'text'),
    (f: FormData) => { f.append('json', '{}'); f.append('json', '{}') },
    (f: FormData) => f.append('json', new Blob(['{}'])),
  ]) {
    const res = await upload(add)
    assert.equal(res.status, 400)
    assert.equal((await res.json()).error, 'WebrpcBadRequest')
  }

  for (const doc of [false, [], 'text']) {
    const form = new FormData()
    form.append('json', JSON.stringify({ doc }))
    form.append('data', new Blob(['hi']))
    assert.equal((await call('HttpApi/UploadNested', { body: form })).status, 400)
  }

  // Node exposes an IncomingMessage stream even for an unframed, bodyless POST.
  const nodeRequest = new IncomingMessage(new Socket())
  nodeRequest.method = 'POST'
  nodeRequest.url = '/rpc/HttpApi/Ping'
  const web = toWebRequest(nodeRequest)
  assert.equal(web.body, null)
  assert.equal((await serveHttpApiRpc(service, null, web))?.status, 200)
}

main().catch(error => { console.error(error); process.exitCode = 1 })
