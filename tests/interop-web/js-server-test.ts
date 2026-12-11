// The generated JavaScript server (jsserver.ridl), in-process: request body
// caps, Content-Type before the body, validation and bigint decoding at any
// depth, withStatus, multipart parts, and schema strings and names that must
// not break the generated code. The JavaScript client decodes bigint values at
// any depth too.
import assert from 'node:assert/strict'
// @ts-expect-error generated JS server has no declaration file
import { Alpha, serveAlphaRpc, serveBetaRpc, withStatus, OddError, WebrpcBadResponseError } from './jsserver.gen.mjs'

type Serve = (service: object, ctx: null, request: Request, options?: object) => Promise<Response | null>

const alpha = {
  get: async (_ctx: null, { n }: { n: bigint }) => {
    assert.equal(typeof n, 'bigint')
    return { n: n + 1n }
  },
  shapes: async (_ctx: null, { shapes }: { shapes: any }) => {
    assert.equal(typeof shapes.byKey.a, 'bigint')
    assert.equal(typeof shapes.grid[1][0], 'bigint')
    assert.equal(typeof shapes.amounts[0], 'bigint')
    return { shapes }
  },
  cycle: async (_ctx: null, { c }: { c: any }) => {
    assert.equal(typeof c.a.id, 'bigint')
    assert.equal(typeof c.a.b.a.id, 'bigint', 'bigint inside a recursive struct')
    return { c }
  },
  tier: async (_ctx: null, { tier }: { tier: string }) => ({ tier }),
  status: async (_ctx: null, { code }: { code: number }) => withStatus(code, {}),
  respond: async () => ({ response: { ok: true } }),
  fail: async () => {
    throw new OddError()
  },
  upload: async (_ctx: null, { data, files }: { data: Blob; files: Blob[] }) => ({ size: data.size + files.length }),
  attach: async (_ctx: null, { doc }: { doc?: { data?: Blob } }) => ({ size: doc?.data?.size ?? 0 }),
  attachCtor: async (_ctx: null, args: { constructor?: { data?: Blob } }) =>
    ({ size: Object.hasOwn(args, 'constructor') ? (args.constructor?.data?.size ?? 0) : -1 }),
  echoNote: async (_ctx: null, note: { text: string; amount?: bigint }) => note,
  download: async (_ctx: null, { status }: { status: number }) => withStatus(status, new File(['hi'], 'hi.txt', { type: 'text/plain' })),
}
const beta = {
  get: async (_ctx: null, { n }: { n: bigint[] }) => {
    assert.ok(n.every((v) => typeof v === 'bigint'))
    return { n }
  },
}

const json = { 'Content-Type': 'application/json' }

const call = async (method: string, init: RequestInit & { duplex?: 'half' }, options?: object, serve: Serve = serveAlphaRpc, service: object = alpha) => {
  const res = await serve(service, null, new Request(`http://localhost/rpc/${serve === serveAlphaRpc ? 'Alpha' : 'Beta'}/${method}`, { method: 'POST', ...init }), options)
  assert.ok(res, `${method}: no response`)
  return res
}

const post = (method: string, body: unknown, options?: object) => call(method, { headers: json, body: JSON.stringify(body) }, options)

const status = async (res: Response | Promise<Response>) => (await res).status

const errorJson = async (res: Response) => {
  assert.equal(res.headers.get('Content-Type'), 'application/json')
  return res.json()
}

// A chunked body: a stream without Content-Length.
const stream = (chunks: string[], onPull?: () => void) => {
  const encoder = new TextEncoder()
  let i = 0
  return new ReadableStream<Uint8Array>({
    pull(controller) {
      onPull?.()
      if (i < chunks.length) controller.enqueue(encoder.encode(chunks[i++]))
      else controller.close()
    },
  }, { highWaterMark: 0 }) // pull only when read
}

const bodySuite = async () => {
  // JSON bodies are capped at 100 KiB by default, also when chunked.
  const big = JSON.stringify({ n: '1', pad: 'x'.repeat(100 << 10) })
  const tooLarge = await post('Get', JSON.parse(big))
  assert.equal(tooLarge.status, 413)
  assert.equal((await errorJson(tooLarge)).error, 'WebrpcBadRequest')
  assert.equal(await status(call('Get', { headers: json, body: stream([big.slice(0, 60000), big.slice(60000)]), duplex: 'half' })), 413, 'chunked body over the cap')
  assert.equal(await status(post('Get', { n: '1', pad: 'x'.repeat(200) }, { maxBodySize: 100 })), 413, 'options.maxBodySize')
  assert.equal(await status(post('Get', { n: '1', pad: 'x'.repeat(200 << 10) }, { maxBodySize: 1 << 20 })), 200, 'a raised maxBodySize')

  // An oversized cloned request: cancelling one branch of a tee'd body must
  // not wait for the other.
  const endless = new ReadableStream<Uint8Array>({ pull: (c) => c.enqueue(new Uint8Array(1000)) }, { highWaterMark: 0 })
  const cloned = new Request('http://localhost/rpc/Alpha/Get', { method: 'POST', headers: json, body: endless, duplex: 'half' } as RequestInit)
  cloned.clone()
  let timer: ReturnType<typeof setTimeout> | undefined
  const timeout = new Promise((_, reject) => (timer = setTimeout(() => reject(new Error('cloned request hangs')), 2000)))
  const clonedRes = (await Promise.race([serveAlphaRpc(alpha, null, cloned, { maxBodySize: 100 }), timeout])) as Response
  clearTimeout(timer)
  assert.equal(clonedRes.status, 413)

  // A client that goes away while the body is read aborts request.signal: the
  // call settles as aborted (499), also when the body stream itself never ends,
  // and the stalled body is cancelled.
  for (const [method, headers] of [['Get', json], ['Upload', { 'Content-Type': 'multipart/form-data; boundary=x' }]] as const) {
    const ac = new AbortController()
    let cancelled = false
    const stalled = new ReadableStream<Uint8Array>({
      start: (c) => c.enqueue(new TextEncoder().encode('{"n":')),
      pull: () => new Promise(() => {}),
      cancel: () => { cancelled = true },
    })
    const pending = serveAlphaRpc(alpha, null, new Request(`http://localhost/rpc/Alpha/${method}`, { method: 'POST', headers, body: stalled, signal: ac.signal, duplex: 'half' } as RequestInit))
    await new Promise((r) => setTimeout(r, 10))
    ac.abort()
    let abortTimer: ReturnType<typeof setTimeout> | undefined
    const hang = new Promise((_, reject) => (abortTimer = setTimeout(() => reject(new Error(`${method}: an aborted body read hangs`)), 2000)))
    const res = (await Promise.race([pending, hang])) as Response
    clearTimeout(abortTimer)
    assert.equal(res.status, 499, method)
    assert.deepEqual(await errorJson(res), { error: 'WebrpcClientAborted', code: -8, msg: 'request aborted by client', status: 499, cause: 'request aborted while reading the body' }, method)
    assert.equal(cancelled, true, method)
  }
  // Already aborted before the read.
  const gone = await serveAlphaRpc(alpha, null, new Request('http://localhost/rpc/Alpha/Get', { method: 'POST', headers: json, body: stream(['{"n":"1"}']), signal: AbortSignal.abort(), duplex: 'half' } as RequestInit))
  assert.equal(gone.status, 499)
  // A host whose body cancel aborts the request (some Node adapters do) keeps the
  // server's own error: the size limit's cancel doesn't turn the 413 into a 499.
  {
    const ac = new AbortController()
    const body = new ReadableStream<Uint8Array>({ pull: (c) => c.enqueue(new Uint8Array(64).fill(32)), cancel: () => ac.abort() }, { highWaterMark: 0 })
    const req = new Request('http://localhost/rpc/Alpha/Get', { method: 'POST', headers: json, body, signal: ac.signal, duplex: 'half' } as RequestInit)
    const res = (await serveAlphaRpc(alpha, null, req, { maxBodySize: 100 }))!
    assert.equal(res.status, 413, 'a cancel that aborts keeps the 413')
    assert.equal(req.signal.aborted, true, 'the cancel aborted the request')
  }
  // A host listener on request.signal, registered before the call, that closes
  // or errors the body on abort doesn't win: the call still settles as aborted.
  for (const end of ['close', 'error'] as const) {
    const ac = new AbortController()
    let ctl!: ReadableStreamDefaultController<Uint8Array>
    const body = new ReadableStream<Uint8Array>({ start: (c) => { ctl = c; c.enqueue(new TextEncoder().encode('{"n":')) } })
    const req = new Request('http://localhost/rpc/Alpha/Get', { method: 'POST', headers: json, body, signal: ac.signal, duplex: 'half' } as RequestInit)
    req.signal.addEventListener('abort', () => (end === 'close' ? ctl.close() : ctl.error(new Error('host ended the body'))))
    const pending = serveAlphaRpc(alpha, null, req)
    await new Promise((r) => setTimeout(r, 10))
    ac.abort()
    const res = (await pending)!
    assert.equal(res.status, 499, `host ${end}s the body on abort`)
    assert.equal((await res.json()).cause, 'request aborted while reading the body')
  }
  // Already aborted, with the whole body buffered before the read: the abort
  // still wins, and the method never runs.
  let served = false
  const buffered = new ReadableStream<Uint8Array>({ start: (c) => { c.enqueue(new TextEncoder().encode('{"n":"1"}')); c.close() } })
  const goneBuffered = await serveAlphaRpc({ ...alpha, get: async () => { served = true; return {} } }, null, new Request('http://localhost/rpc/Alpha/Get', { method: 'POST', headers: json, body: buffered, signal: AbortSignal.abort(), duplex: 'half' } as RequestInit))
  assert.equal(goneBuffered.status, 499)
  assert.equal((await errorJson(goneBuffered)).cause, 'request aborted while reading the body')
  assert.equal(served, false)

  // Upload bodies are capped by options.maxUploadSize.
  const form = () => {
    const f = new FormData()
    f.append('data', new Blob(['x'.repeat(1000)]))
    return f
  }
  assert.equal(await status(call('Upload', { body: form() }, { maxUploadSize: 500 })), 413, 'options.maxUploadSize')
  assert.equal(await status(call('Upload', { body: form() })), 200, 'upload under the default cap')

  // The Content-Type is checked before the body is parsed. A body of unknown
  // length without one is read only to its first byte, to tell an empty body.
  let pulls = 0
  const noType = await call('Get', { body: stream(['{"n"', ':"1"}'], () => { pulls++ }), duplex: 'half' })
  assert.equal(noType.status, 400)
  assert.match((await errorJson(noType)).cause, /unsupported Content-Type/)
  assert.equal(pulls, 1, 'a body without Content-Type is read no further than its first chunk')
  assert.equal(await status(call('Get', { headers: { 'Content-Type': 'text/plain' }, body: '{"n":"1"}' })), 400, 'wrong Content-Type')
  assert.equal(await status(call('Status', { headers: { 'Content-Length': '0' }, body: '' })), 400, 'Content-Length: 0 is {}: required code is missing')
  assert.equal(await status(call('Respond', {})), 200, 'no body and no Content-Type is {}')
  assert.equal(await status(call('Respond', { headers: { 'Content-Length': '0' }, body: '' })), 200, 'Content-Length: 0 without Content-Type is {}')
}

const validationSuite = async () => {
  // bigint: a signed decimal string, at any depth, scoped per service and method.
  assert.deepEqual(await (await post('Get', { n: '-12345678901234567890' })).json(), { n: '-12345678901234567889' })
  for (const n of ['', '0x10', '1e3', ' 1', '1.5', 12]) {
    assert.equal(await status(post('Get', { n })), 400, `bigint ${JSON.stringify(n)}`)
  }
  const beta1 = await call('Get', { headers: json, body: JSON.stringify({ n: ['1', '2'] }) }, undefined, serveBetaRpc, beta)
  assert.deepEqual(await beta1.json(), { n: ['1', '2'] }, 'Beta.Get decodes its own []bigint')

  const shapes = { byKey: { a: '1' }, grid: [[], ['2', '3']], amounts: ['4'], counts: { a: 1 }, items: { x: { id: 1 } }, nothing: null }
  assert.equal(await status(post('Shapes', { shapes })), 200, 'nested bigint shapes')
  const bad: { [name: string]: object } = {
    'bad bigint in a map': { ...shapes, byKey: { a: 'x' } },
    'bad bigint in a nested list': { ...shapes, grid: [['x']] },
    'bad bigint through a list alias': { ...shapes, amounts: ['x'] },
    'wrong map value type': { ...shapes, counts: { a: 'one' } },
    'invalid struct as a map value': { ...shapes, items: { x: { id: 'one' } } },
    'non-null value for the null type': { ...shapes, nothing: 1 },
    'invalid struct through a struct alias': { ...shapes, alias: { id: 'one' } },
  }
  for (const [name, value] of Object.entries(bad)) {
    assert.equal(await status(post('Shapes', { shapes: value })), 400, name)
  }

  assert.equal(await status(post('Cycle', { c: { a: { id: '1', b: { a: { id: '2' } } } } })), 200, 'recursive structs')
  assert.equal(await status(post('Cycle', { c: { a: { id: '1', b: { a: { id: 'x' } } } } })), 400, 'bad bigint inside a recursive struct')

  // Schema strings with quotes and backticks.
  assert.deepEqual(await (await post('Tier', { tier: "it's pro" })).json(), { tier: "it's pro" })
  assert.equal(await status(post('Tier', { tier: 'Pro' })), 400)
  const odd = await post('Fail', {})
  assert.equal(odd.status, 418)
  assert.equal((await errorJson(odd)).msg, 'it\'s a `tick` and ${x}')

  // A struct named Response does not shadow the platform's Response.
  assert.deepEqual(await (await post('Respond', {})).json(), { response: { ok: true } })
}

const statusSuite = async () => {
  for (const code of [204, 205, 304]) {
    const res = await post('Status', { code })
    assert.equal(res.status, code)
    assert.equal(await res.text(), '', `${code} has no body`)
  }
  assert.equal(await status(post('Status', { code: 201 })), 201)

  const download = await post('Download', { status: 203 })
  assert.equal(download.status, 203, 'withStatus on a download')
  assert.equal(await download.text(), 'hi')
  const notModified = await post('Download', { status: 304 })
  assert.equal(notModified.status, 304)
  assert.equal(await notModified.text(), '')
}

const multipartSuite = async () => {
  const upload = (build: (form: FormData) => void) => {
    const form = new FormData()
    build(form)
    return call('Upload', { body: form })
  }
  assert.equal(await status(upload((f) => { f.append('data', new Blob(['a'])); f.append('files', new Blob(['b'])) })), 200)
  const twice = await upload((f) => { f.append('data', new Blob(['a'])); f.append('data', new Blob(['b'])) })
  assert.equal(twice.status, 400, 'two parts for one file')
  assert.match((await errorJson(twice)).cause, /must be a single file/)
  assert.equal(await status(upload((f) => f.append('data', 'text'))), 400, 'a text part for a file')
  assert.equal(await status(upload((f) => { f.append('data', new Blob(['a'])); f.append('files', 'text') })), 400, 'a text part among repeated files')
  assert.equal(await status(upload((f) => { f.append('json', new Blob(['{}'])); f.append('data', new Blob(['a'])) })), 400, 'a file as the json part')
  assert.equal(await status(upload((f) => { f.append('json', '{}'); f.append('json', '{}'); f.append('data', new Blob(['a'])) })), 400, 'two json parts')

  // A file field of a struct argument.
  const attach = async (json: string | null, file?: Blob) => {
    const form = new FormData()
    if (json !== null) form.append('json', json)
    if (file) form.append('data', file)
    return call('Attach', { body: form })
  }
  assert.deepEqual(await (await attach('{"doc":{"title":"t"}}', new Blob(['abc']))).json(), { size: 3 })
  assert.deepEqual(await (await attach(null, new Blob(['ab']))).json(), { size: 2 }, 'struct synthesized for its file part')
  assert.deepEqual(await (await attach('{"doc":null}', new Blob(['a']))).json(), { size: 1 }, 'null struct synthesized for its file part')
  assert.deepEqual(await (await attach('{}')).json(), { size: 0 }, 'neither struct nor part')
  const notObject = await attach('{"doc":42}', new Blob(['a']))
  assert.equal(notObject.status, 400, 'a non-object struct argument with a file part')
  assert.match((await errorJson(notObject)).cause, /invalid argument: doc/)

  // An argument named like an Object.prototype property is read as an own
  // property only: absent from the JSON, it is synthesized for its file part.
  const ctorForm = new FormData()
  ctorForm.append('data', new Blob(['abcd']))
  const ctor = await call('AttachCtor', { body: ctorForm })
  assert.equal(ctor.status, 200, 'argument named constructor')
  assert.deepEqual(await ctor.json(), { size: 4 })

  // The generated client uploads through the platform FormData, although a
  // schema struct is named FormData too.
  const client = new Alpha('http://localhost', (input: RequestInfo, init?: RequestInit) =>
    serveAlphaRpc(alpha, null, new Request(input, init)).then((res: Response | null) => res ?? new Response(null, { status: 404 })))
  assert.deepEqual(await client.upload({ data: new Blob(['abc']), files: [new Blob(['d'])] }), { size: 4 })
}

const clientSuite = async () => {
  const serverFetch = (service: object) => (input: RequestInfo, init?: RequestInit) =>
    serveAlphaRpc(service, null, new Request(input, init)).then((res: Response | null) => res ?? new Response(null, { status: 404 }))
  const client = new Alpha('http://localhost', serverFetch(alpha))

  const shapes = { byKey: { a: 1n }, grid: [[], [2n, 3n]], amounts: [4n], counts: { a: 1 }, items: { x: { id: 1 } }, nothing: null }
  const { shapes: got } = await client.shapes({ shapes })
  assert.deepEqual(got, shapes, 'nested bigint shapes round-trip as BigInt')

  const { c } = await client.cycle({ c: { a: { id: 1n, b: { a: { id: 2n } } } } })
  assert.equal(c.a.b.a.id, 2n, 'bigint inside a recursive struct')

  // A malformed bigint in a response is a WebrpcBadResponseError.
  const bad = new Alpha('http://localhost', serverFetch({ ...alpha, get: async () => ({ n: '0x10' }) }))
  await assert.rejects(bad.get({ n: 1n }), (err: unknown) => err instanceof WebrpcBadResponseError)

  // A body that fails to read is a WebrpcBadResponseError, not the native error.
  const broken = new Alpha('http://localhost', async () =>
    new Response(new ReadableStream({ start: (c) => c.error(new Error('connection reset')) }), { status: 200 }))
  await assert.rejects(broken.get({ n: 1n }), (err: any) =>
    err instanceof WebrpcBadResponseError && err.status === 200 && err.cause === 'res.text(): connection reset')

  // An abort while reading the body reaches the caller unchanged: an AbortError
  // by name, or any reason when the request's signal is aborted.
  const abortError = new DOMException('The operation was aborted.', 'AbortError')
  const aborting = new Alpha('http://localhost', async () =>
    new Response(new ReadableStream({ start: (c) => c.error(abortError) }), { status: 200 }))
  await assert.rejects(aborting.get({ n: 1n }), (err: unknown) => err === abortError)

  const reason = new Error('user navigated away')
  const controller = new AbortController()
  const slow = new Alpha('http://localhost', async (_input: RequestInfo, init?: RequestInit) =>
    new Response(new ReadableStream({ start: (c) => init?.signal?.addEventListener('abort', () => c.error(init.signal?.reason)) }), { status: 200 }))
  const pending = slow.get({ n: 1n }, {}, controller.signal)
  controller.abort(reason)
  await assert.rejects(pending, (err: unknown) => err === reason)

  // Any abort reason passes through, NaN included (compared with Object.is).
  const nanController = new AbortController()
  const nanCall = slow.get({ n: 1n }, {}, nanController.signal)
  nanController.abort(NaN)
  await assert.rejects(nanCall, (err: unknown) => Number.isNaN(err))

  // A transport failure that races an abort is still a bad response.
  const racing = new AbortController()
  const torn = new Alpha('http://localhost', async (_input: RequestInfo, init?: RequestInit) =>
    new Response(new ReadableStream({ start: (c) => init?.signal?.addEventListener('abort', () => c.error(new TypeError('terminated'))) }), { status: 200 }))
  const racingCall = torn.get({ n: 1n }, {}, racing.signal)
  racing.abort(new Error('cancelled'))
  await assert.rejects(racingCall, (err: any) =>
    err instanceof WebrpcBadResponseError && err.cause === 'res.text(): terminated')

  // A rejection with undefined or null is wrapped too.
  for (const value of [undefined, null]) {
    const odd = new Alpha('http://localhost', async () =>
      new Response(new ReadableStream({ start: (c) => c.error(value) }), { status: 200 }))
    await assert.rejects(odd.get({ n: 1n }), (err: any) =>
      err instanceof WebrpcBadResponseError && err.cause === `res.text(): ${value}`)
  }

  // A rejection that can't be turned into a string is still wrapped.
  for (const value of [Object.create(null), { toString: () => { throw new Error('no') } }]) {
    const odd = new Alpha('http://localhost', async () =>
      new Response(new ReadableStream({ start: (c) => c.error(value) }), { status: 200 }))
    await assert.rejects(odd.get({ n: 1n }), (err: any) =>
      err instanceof WebrpcBadResponseError && err.cause === 'res.text(): unknown error')
  }
  // A succinct method's body is its output struct as is, null included, as in the
  // TypeScript client; a method with named outputs needs a JSON object.
  const nullBody = new Alpha('http://localhost', async () => new Response('null', { status: 200 }))
  assert.equal(await nullBody.echoNote({ text: 'a' }), null)
  await assert.rejects(nullBody.respond(), (err: any) =>
    err instanceof WebrpcBadResponseError && err.cause === 'expected a JSON object: response text: null')
  const served = new Alpha('http://localhost', async (input: RequestInfo, init?: RequestInit) =>
    (await serveAlphaRpc(alpha, null, new Request(input, init))) ?? new Response(null, { status: 404 }))
  assert.deepEqual(await served.echoNote({ text: 'b', amount: 2n ** 70n }), { text: 'b', amount: 2n ** 70n })

}

const main = async () => {
  await bodySuite()
  await validationSuite()
  await statusSuite()
  await multipartSuite()
  await clientSuite()
  console.log('All JavaScript server tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
