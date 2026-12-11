// End-to-end interoperability tests for the webrpc `file` core type between
// the Go and TypeScript/JavaScript generators.
//
// The TypeScript client (client.gen.ts), JavaScript client (client.gen.mjs)
// and TypeScript server (server.gen.ts) are generated from the golang-basics
// example schema (_examples/golang-basics/example.ridl). The same client
// suite (plain JSON method, multipart file upload, raw-body file download
// with a byte-compare against the upload, and the JSON error envelope) runs
// in six directions:
//
//   1. TypeScript client -> Go server (go run ../../_examples/golang-basics)
//   2. JavaScript client -> Go server (same instance)
//   3. TypeScript client -> TypeScript server (in-process, node:http)
//   4. JavaScript client -> TypeScript server (same instance)
//   5. TypeScript client -> JavaScript server (server.gen.mjs, node:http)
//   6. JavaScript client -> JavaScript server (same instance)
//
// Go client <-> Go server is covered by the golang-basics example test.
//
// Usage: make test (or: npm install && npm test)
import assert from 'node:assert/strict'
import { ChildProcess, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { once } from 'node:events'
import http from 'node:http'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import * as tsClient from './client.gen'
import { Example, WebrpcFile } from './client.gen'
import { ExampleServer, Intent, Kind, UserNotFoundError, serveExampleRpc } from './server.gen'
// @ts-expect-error generated JS server has no declaration file
import { serveExampleRpc as serveExampleRpcJs, UserNotFoundError as JsUserNotFoundError } from './server.gen.mjs'

const GO_SERVER_PORT = 14243
const GO_SERVER_DIR = '../../_examples/golang-basics'

const fileBytes = async (file: WebrpcFile): Promise<Uint8Array> => {
  return new Uint8Array(await (await file.blob()).arrayBuffer())
}

// clientSuite runs the file upload/download test suite against a running
// Example server (Go or TypeScript) at the given address. The client is the
// generated TypeScript client, or the generated JavaScript client (which has
// the same call surface, but no type declarations).
const clientSuite = async (client: Example, userId: number) => {
  // Plain JSON method on a service that also transfers files.
  const { status } = await client.status()
  assert.equal(status, true, 'expected status to be true')

  // File upload: a multipart request carrying the JSON arguments and the file.
  const avatarBytes = new Uint8Array(randomBytes(1024))
  const avatar = new File([avatarBytes], 'me.png', { type: 'image/png' })
  const { size } = await client.uploadAvatar({ userId, avatar })
  assert.equal(size, avatarBytes.length, 'uploaded avatar size mismatch')

  // File download: metadata from the headers, bytes compared to the upload.
  const download = await client.downloadAvatar({ userId })
  assert.equal(download.name, 'me.png', 'downloaded avatar name mismatch')
  assert.equal(download.contentType, 'image/png', 'downloaded avatar content type mismatch')
  assert.equal(download.size, avatarBytes.length, 'downloaded avatar size mismatch')
  assert.deepEqual(await fileBytes(download), avatarBytes, 'downloaded avatar bytes mismatch')

  // Errors still arrive as the standard webrpc JSON error envelope, even on
  // file download methods.
  await assert.rejects(
    client.downloadAvatar({ userId: 999999 }),
    (err: unknown) => err instanceof Error && err.name === 'UserNotFound' && (err as { code?: number }).code === 1000 && (err as { status?: number }).status === 404,
    'expected UserNotFound error for a missing avatar',
  )
}

// createExampleService is a TypeScript implementation of the Example service,
// mirroring the Go implementation in the golang-basics example. notFound builds
// the UserNotFound error of the server that hosts it (TypeScript or JavaScript).
const createExampleService = (notFound: (cause: string) => Error = (cause) => new UserNotFoundError({ cause })): ExampleServer => {
  const avatars = new Map<number, File>()
  const user = { id: 1, USERNAME: 'hihi', role: 'user', kind: Kind.Admin, intent: Intent.openSession }

  return {
    async ping() { return {} },
    async status() { return { status: true } },
    async version() { return { version: { webrpcVersion: 'v1', schemaVersion: 'v1.0.0', schemaHash: '' } } },
    async getUser() { return { code: 200, user, profile: '' } },
    async getUserV2() { return { code: 200, user, profile: '' } },
    async findUser(_ctx, { s }) { return { name: s.q, user: { ...user, USERNAME: s.q } } },
    async getIntents() { return { intents: [Intent.openSession, Intent.closeSession] } },
    async countIntents() { return { count: { [Intent.openSession]: 1 } } },

    // The avatar arrives as a native File parsed from the multipart request
    // body, alongside the JSON-decoded scalar fields of the request.
    async uploadAvatar(_ctx, { userId, avatar }) {
      const file = avatar instanceof File ? avatar : new File([avatar], 'avatar', { type: avatar.type })
      avatars.set(userId, file)
      return { size: file.size }
    },

    // Download methods return the file to be streamed as the raw response
    // body; a File carries the filename for the Content-Disposition header.
    async downloadAvatar(_ctx, { userId }) {
      const avatar = avatars.get(userId)
      if (!avatar) {
        throw notFound(`no avatar for user ${userId}`)
      }
      return avatar
    },
  }
}

// createExampleHttpServer hosts a generated handler on a plain node:http
// server, adapting IncomingMessage/ServerResponse to the web-standard
// Request/Response pair the generated handler works with.
const createExampleHttpServer = (handle: (request: Request) => Promise<Response | null>): http.Server => {
  return http.createServer(async (req, res) => {
    try {
      const response = await handle(toWebRequest(req))
      if (response === null) {
        res.writeHead(404, { 'Content-Type': 'text/plain' })
        res.end('Not Found\n')
        return
      }
      await sendWebResponse(res, response)
    } catch (err) {
      console.error(err)
      if (!res.headersSent) {
        res.writeHead(500, { 'Content-Type': 'text/plain' })
      }
      if (!res.writableEnded) {
        res.end('Internal Server Error\n')
      }
    }
  })
}

const toWebRequest = (req: http.IncomingMessage): Request => {
  const method = (req.method || 'GET').toUpperCase()
  const headers = new Headers()
  for (const [key, value] of Object.entries(req.headers)) {
    if (value === undefined) continue
    if (Array.isArray(value)) {
      for (const v of value) headers.append(key, v)
    } else {
      headers.set(key, value)
    }
  }
  const init: RequestInit & { duplex?: 'half' } = { method, headers }
  if (method !== 'GET' && method !== 'HEAD') {
    init.body = Readable.toWeb(req) as unknown as BodyInit
    init.duplex = 'half'
  }
  return new Request(`http://${req.headers.host || 'localhost'}${req.url || '/'}`, init)
}

const sendWebResponse = async (res: http.ServerResponse, response: Response): Promise<void> => {
  const headers: Record<string, string> = {}
  response.headers.forEach((value, key) => {
    headers[key] = value
  })
  res.writeHead(response.status, headers)
  if (response.body) {
    await pipeline(Readable.fromWeb(response.body as unknown as import('node:stream/web').ReadableStream), res)
  } else {
    res.end()
  }
}

const waitForServer = async (addr: string, timeoutMs = 60_000) => {
  const deadline = Date.now() + timeoutMs
  for (;;) {
    try {
      await fetch(addr, { method: 'HEAD' })
      return
    } catch {
      if (Date.now() > deadline) {
        throw new Error(`server at ${addr} did not come up within ${timeoutMs}ms`)
      }
      await new Promise((resolve) => setTimeout(resolve, 100))
    }
  }
}

const stopGoServer = async (child: ChildProcess) => {
  if (child.exitCode === null && child.pid !== undefined) {
    // Kill the whole process group: `go run` spawns the compiled binary as a
    // child process which would otherwise outlive it.
    try {
      process.kill(-child.pid, 'SIGKILL')
    } catch {
      child.kill('SIGKILL')
    }
    await once(child, 'exit')
  }
}

// hostnameNormalizationSuite runs against the TypeScript client class, or the
// JavaScript one with the same call surface.
const hostnameNormalizationSuite = async (Example: ExampleClass) => {
  const requested: string[] = []
  const recordingFetch: typeof fetch = async (input) => {
    requested.push(String(input))
    return new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } })
  }

  await new Example(`https://example.com${'/'.repeat(8192)}`, recordingFetch).ping()
  assert.equal(requested.pop(), 'https://example.com/v1/Example/Ping')

  const interiorSlashes = `https://example.com/${'/'.repeat(8192)}endpoint`
  await new Example(interiorSlashes, recordingFetch).ping()
  assert.equal(requested.pop(), `${interiorSlashes}/v1/Example/Ping`)

  await new Example('////', recordingFetch).ping()
  assert.equal(requested.pop(), '/v1/Example/Ping')

  await new Example('https://example.com', recordingFetch).ping()
  assert.equal(requested.pop(), 'https://example.com/v1/Example/Ping')
}

type ExampleClass = new (hostname: string, fetch: typeof globalThis.fetch) => Example

// errorSuite checks how a client reads failed responses, with a stub fetch:
// webrpc error objects map to error classes by code, any other body is a bad
// response, and a fetch that throws is a failed request. It runs against the
// TypeScript client module, or the JavaScript one, which must behave the same.
const errorSuite = async (client: typeof tsClient) => {
  const call = (status: number, body: string) =>
    new client.Example('http://localhost', async () => new Response(body, { status })).getUserV2({ userId: 1, prefs: {} })

  for (const body of ['null', '5', '[1]', '"text"', 'not json']) {
    await assert.rejects(call(500, body), (err: unknown) => {
      assert.ok(err instanceof client.WebrpcBadResponseError, `body ${body}: ${err}`)
      assert.equal(err.status, 500)
      return true
    })
  }
  await assert.rejects(call(404, JSON.stringify({ error: 'UserNotFound', code: 1000, msg: 'User not found', cause: 'no 1', status: 404 })), (err: unknown) => {
    assert.ok(err instanceof client.UserNotFoundError)
    assert.ok(err instanceof client.WebrpcError)
    assert.deepEqual([err.name, err.code, err.message, err.status, err.cause], ['UserNotFound', 1000, 'User not found', 404, 'no 1'])
    return true
  })
  await assert.rejects(call(418, JSON.stringify({ error: 'Teapot', code: 7777, status: 418 })), (err: unknown) => {
    assert.equal(Object.getPrototypeOf(err), client.WebrpcError.prototype, 'an unknown code is the base WebrpcError')
    assert.deepEqual([(err as InstanceType<typeof client.WebrpcError>).code, (err as InstanceType<typeof client.WebrpcError>).status], [7777, 418])
    return true
  })
  await assert.rejects(call(400, JSON.stringify({ msg: 'no code', status: 400 })), client.WebrpcEndpointError)
  // An object without a numeric code is an endpoint error (code 0), as in the TypeScript client.
  for (const body of [{ unexpected: true }, { code: '7' }, { message: 'bad gateway' }, { status: '502' }]) {
    await assert.rejects(call(502, JSON.stringify(body)), (err: unknown) => {
      assert.ok(err instanceof client.WebrpcEndpointError, `${JSON.stringify(body)}: ${err}`)
      // Without a status in the error object, it is the HTTP status, not the class default of 400.
      assert.deepEqual([err.name, err.code, err.status], ['WebrpcEndpoint', 0, 502])
      return true
    })
  }
  // The same holds for a known code: the HTTP status, not the class default of 404.
  await assert.rejects(call(410, JSON.stringify({ error: 'UserNotFound', code: 1000 })), (err: unknown) => {
    assert.ok(err instanceof client.UserNotFoundError)
    assert.equal(err.status, 410)
    return true
  })
  // A status in the error object wins over the HTTP status.
  await assert.rejects(call(502, JSON.stringify({ error: 'UserNotFound', code: 1000, status: 404 })), (err: unknown) => {
    assert.ok(err instanceof client.UserNotFoundError)
    assert.equal(err.status, 404)
    return true
  })
  await assert.rejects(
    new client.Example('http://localhost', async () => { throw new TypeError('network down') }).ping(),
    (err: unknown) => err instanceof client.WebrpcRequestFailedError && String(err.cause).includes('network down'),
  )

  // Every request carries the Webrpc header; an empty body is the zero result of a method without outputs.
  let sent: Headers | undefined
  await new client.Example('http://localhost', async (_input, init) => {
    sent = new Headers(init?.headers)
    return new Response('', { status: 200 })
  }).ping()
  assert.equal(sent?.get(client.WebrpcHeader), client.WebrpcHeaderValue)

  // The server's msg and error fields win; non-string names and messages fall
  // back to the error class defaults.
  const callPing = (body: object) =>
    new client.Example('http://localhost', async () => new Response(JSON.stringify(body), { status: 404 })).ping()
  await assert.rejects(callPing({ error: 'UserNotFound', code: 1000, msg: 'custom message', status: 404 }), (err: unknown) => {
    assert.ok(err instanceof client.UserNotFoundError)
    assert.deepEqual([err.name, err.message], ['UserNotFound', 'custom message'])
    return true
  })
  await assert.rejects(callPing({ name: 7, message: 9, error: false, msg: null, code: 1000 }), (err: unknown) => {
    assert.ok(err instanceof client.UserNotFoundError)
    assert.deepEqual([err.name, err.message], ['UserNotFound', 'User not found'])
    return true
  })
}

// clientGuardSuite checks a client's own guards, with a stub fetch. It runs
// against the TypeScript client module and the JavaScript one. client is any,
// because the suite also passes headers the types don't describe.
const clientGuardSuite = async (client: any) => {
  // A method with named outputs needs a JSON object body, also without bigint. A
  // succinct method's body is its output struct as is, null included.
  for (const body of ['null', '[1]', '5', '"text"']) {
    const api = new client.Example('http://localhost', async () => new Response(body, { status: 200 }))
    await assert.rejects(api.status(), (err: any) => {
      assert.ok(err instanceof client.WebrpcBadResponseError, `body ${body}: ${err}`)
      assert.equal(err.cause, `expected a JSON object: response text: ${body}`)
      return true
    })
  }

  const succinct = new client.Example('http://localhost', async () => new Response('null', { status: 200 }))
  assert.equal(await succinct.getUserV2({ userId: 1, prefs: {} }), null)

  // A caller's header named like one the client sets, in any letter case, is
  // dropped rather than sent alongside it; other headers pass through.
  const sent: Headers[] = []
  const raw: Record<string, string>[] = []
  const recording = new client.Example('http://localhost', async (_input: string, init: RequestInit) => {
    raw.push(init.headers as Record<string, string>)
    sent.push(new Headers(init.headers))
    return new Response('{}', { status: 200 })
  })
  // A header named __proto__ is an entry like any other.
  const callerHeaders = { webrpc: 'custom', 'content-type': 'text/plain', 'X-Trace': 'abc', ['__proto__']: 'proto' }
  await recording.ping(callerHeaders)
  await recording.uploadAvatar({ userId: 1, avatar: new Blob(['x']) }, callerHeaders)
  for (const headers of sent) {
    assert.equal(headers.get('webrpc'), client.WebrpcHeaderValue)
    assert.equal(headers.get('x-trace'), 'abc')
  }
  assert.equal(sent.length, 2)
  // Checked on the object passed to fetch: Node's Headers itself skips a __proto__ key.
  for (const headers of raw) {
    assert.ok(Object.hasOwn(headers, '__proto__'))
    assert.equal(headers['__proto__'], 'proto')
  }
  assert.equal(sent[0]!.get('content-type'), 'application/json')

  // An abort at the fetch stage reaches the caller unchanged, as it does while the body
  // is read: the AbortError, or the very reason the signal was aborted with.
  const failing = new client.Example('http://localhost', async (_input: string, init: RequestInit) => {
    init.signal?.throwIfAborted()
    throw new TypeError('network down')
  })
  for (const reason of [undefined, new Error('stop'), NaN]) {
    const signal = AbortSignal.abort(reason)
    const error = await failing.ping(undefined, signal).catch((err: unknown) => err)
    assert.ok(Object.is(error, signal.reason), `abort(${String(reason)}): got ${error}`)
    assert.ok(!(error instanceof client.WebrpcError))
    if (reason === undefined) assert.equal(error.name, 'AbortError')
  }
  // The reason is matched by identity, before anything of it is read: one whose name
  // can't be read still reaches the caller unchanged.
  {
    const unreadable = new Error('stop')
    Object.defineProperty(unreadable, 'name', { get() { throw new Error('name getter') } })
    const signal = AbortSignal.abort(unreadable)
    assert.equal(await failing.ping(undefined, signal).catch((err: unknown) => err), unreadable)
  }
  // A WebrpcError that is not the reason is never the abort, whatever its name.
  {
    const named = new client.WebrpcError({ name: 'AbortError', message: 'not an abort' })
    const throwsNamed = new client.Example('http://localhost', async () => { throw named })
    for (const signal of [undefined, AbortSignal.abort()]) {
      await assert.rejects(throwsNamed.ping(undefined, signal), (err: any) =>
        err !== named && err instanceof client.WebrpcRequestFailedError && err.cause === 'fetch(): not an abort')
    }
    // As the reason itself, it is the abort.
    assert.equal(await failing.ping(undefined, AbortSignal.abort(named)).catch((err: unknown) => err), named)
  }
  // Any other failure is a failed request, also one that races an abort.
  const networkDown = (err: any) => err instanceof client.WebrpcRequestFailedError && err.cause === 'fetch(): network down'
  await assert.rejects(failing.ping(), networkDown)
  const racing = new client.Example('http://localhost', async () => { throw new TypeError('network down') })
  await assert.rejects(racing.ping(undefined, AbortSignal.abort()), networkDown)

  // A thrown value whose text can't be read still becomes a WebrpcError (#692).
  const hostile = new Error('hidden')
  Object.defineProperty(hostile, 'message', { get() { throw new Error('message getter') } })
  for (const thrown of [hostile, Object.create(null)]) {
    const odd = new client.Example('http://localhost', async () => { throw thrown })
    await assert.rejects(odd.ping(), (err: any) => err instanceof client.WebrpcRequestFailedError && err.cause === 'fetch(): unknown error')
  }

  // A fetch that throws synchronously is a failed request too.
  const throwing = new client.Example('http://localhost', () => { throw new TypeError('sync failure') })
  await assert.rejects(throwing.ping(), (err: any) =>
    err instanceof client.WebrpcRequestFailedError && err.cause === 'fetch(): sync failure')
}

const main = async () => {
  // The generated plain-JavaScript client, running the same suites. It ships
  // without type declarations, hence the dynamic import.
  // @ts-expect-error client.gen.mjs has no type declarations
  const jsClient = await import('./client.gen.mjs')

  await hostnameNormalizationSuite(Example)
  await hostnameNormalizationSuite(jsClient.Example)
  await errorSuite(tsClient)
  await errorSuite(jsClient)
  await clientGuardSuite(tsClient)
  await clientGuardSuite(jsClient)

  // 1. + 2. TypeScript and JavaScript clients vs the Go example server.
  const goServer = spawn('go', ['run', '.'], {
    cwd: GO_SERVER_DIR,
    env: { ...process.env, PORT: String(GO_SERVER_PORT) },
    stdio: ['ignore', 'inherit', 'inherit'],
    detached: true,
  })
  goServer.on('error', (err) => {
    console.error(`failed to start go server: ${err.message}`)
    process.exit(1)
  })
  try {
    const goServerUrl = `http://localhost:${GO_SERVER_PORT}`
    await waitForServer(goServerUrl)
    console.log('--- interop 1/6: TypeScript client -> Go server')
    await clientSuite(new Example(goServerUrl, fetch), 1001)
    console.log('OK')
    console.log('--- interop 2/6: JavaScript client -> Go server')
    await clientSuite(new jsClient.Example(goServerUrl, fetch), 1002)
    console.log('OK')
  } finally {
    await stopGoServer(goServer)
  }

  // 3. + 4. TypeScript and JavaScript clients vs the TypeScript server.
  const tsService = createExampleService()
  const tsServer = createExampleHttpServer((request) => serveExampleRpc(tsService, null, request))
  await new Promise<void>((resolve) => tsServer.listen(0, resolve))
  const tsAddress = tsServer.address()
  if (tsAddress === null || typeof tsAddress === 'string') {
    throw new Error('unexpected TypeScript server address')
  }
  const tsServerUrl = `http://localhost:${tsAddress.port}`
  try {
    console.log('--- interop 3/6: TypeScript client -> TypeScript server')
    await clientSuite(new Example(tsServerUrl, fetch), 1003)
    console.log('OK')
    console.log('--- interop 4/6: JavaScript client -> TypeScript server')
    await clientSuite(new jsClient.Example(tsServerUrl, fetch), 1004)
    console.log('OK')
  } finally {
    tsServer.close()
  }

  // 5. + 6. TypeScript and JavaScript clients vs the JavaScript server.
  const jsService = createExampleService((cause) => new JsUserNotFoundError({ cause }))
  const jsServer = createExampleHttpServer((request) => serveExampleRpcJs(jsService, null, request))
  await new Promise<void>((resolve) => jsServer.listen(0, resolve))
  const jsAddress = jsServer.address()
  if (jsAddress === null || typeof jsAddress === 'string') {
    throw new Error('unexpected JavaScript server address')
  }
  const jsServerUrl = `http://localhost:${jsAddress.port}`
  try {
    console.log('--- interop 5/6: TypeScript client -> JavaScript server')
    await clientSuite(new Example(jsServerUrl, fetch), 1005)
    console.log('OK')
    console.log('--- interop 6/6: JavaScript client -> JavaScript server')
    await clientSuite(new jsClient.Example(jsServerUrl, fetch), 1006)
    console.log('OK')

    // The JavaScript server writes the same webrpc error JSON as the TypeScript server.
    const missing = () => new Request(`${jsServerUrl}/v1/Example/DownloadAvatar`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ userId: 999999 }),
    })
    const jsError = await fetch(missing())
    const tsError = await serveExampleRpc(tsService, null, missing())
    assert.ok(tsError)
    assert.equal(jsError.status, tsError.status, 'JS and TS servers differ in the error status')
    assert.deepEqual(await jsError.json(), await tsError.json(), 'JS and TS servers differ in the error JSON')
  } finally {
    jsServer.close()
  }

  console.log('all interop tests passed')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
