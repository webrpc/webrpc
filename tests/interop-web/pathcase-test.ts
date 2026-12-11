import assert from 'node:assert/strict'
import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import http from 'node:http'
import net from 'node:net'
import { Readable } from 'node:stream'
import type { ReadableStream as NodeReadableStream } from 'node:stream/web'

import { PathCase as TsPathCaseClient } from './pathcaseClient.gen'
import { servePathCaseRpc, type PathCaseServer } from './pathcaseServer.gen'
// @ts-expect-error generated JS client has no declaration file
import { PathCase as JsPathCaseClient } from './pathcaseClient.gen.mjs'
// @ts-expect-error generated JS server has no declaration file
import { servePathCaseRpc as servePathCaseRpcJs } from './pathcaseServer.gen.mjs'
import { servePathCaseRestRpc, type PathCaseRestServer } from './pathcaseRestServer.gen'

const freePort = async (): Promise<number> => {
  const srv = net.createServer()
  srv.listen(0, '127.0.0.1')
  await once(srv, 'listening')
  const { port } = srv.address() as net.AddressInfo
  srv.close()
  await once(srv, 'close')
  return port
}

const pathCaseService: PathCaseServer<null> = {
  getUser: async (_ctx, req) => ({ name: `user-${req.id}` }),
  ping: async () => ({}),
}

const pathCaseRestService: PathCaseRestServer<null> = {
  getUser: async (_ctx, req) => ({ name: `user-${req.id}` }),
  ping: async () => ({}),
  listUsers: async () => ({ names: ['alice', 'bob'] }),
}

const createHttpServer = (handler: (req: Request) => Promise<Response | null>) =>
  http.createServer(async (nodeReq, nodeRes) => {
    const url = `http://${nodeReq.headers.host ?? '127.0.0.1'}${nodeReq.url ?? '/'}`
    const headers = new Headers()
    for (const [key, value] of Object.entries(nodeReq.headers)) {
      if (value !== undefined) {
        if (Array.isArray(value)) {
          for (const v of value) headers.append(key, v)
        } else {
          headers.set(key, value)
        }
      }
    }
    const method = nodeReq.method ?? 'GET'
    const hasBody = method !== 'GET' && method !== 'HEAD'
    const request = new Request(url, {
      method,
      headers,
      body: hasBody ? (Readable.toWeb(nodeReq) as unknown as BodyInit) : undefined,
      ...(hasBody ? { duplex: 'half' as const } : {}),
    })
    const response = (await handler(request)) ?? new Response('not found', { status: 404 })
    const outHeaders: Record<string, string> = {}
    response.headers.forEach((v, k) => {
      outHeaders[k] = v
    })
    nodeRes.writeHead(response.status, outHeaders)
    if (response.body) {
      Readable.fromWeb(response.body as unknown as NodeReadableStream).pipe(nodeRes)
    } else {
      nodeRes.end()
    }
  })

const waitForServer = async (url: string, child: ChildProcess) => {
  for (let i = 0; i < 100; i++) {
    if (child.exitCode !== null) {
      throw new Error(`webrpc-test server exited early with code ${child.exitCode}`)
    }
    try {
      await fetch(url, { method: 'POST' })
      if (child.exitCode !== null) {
        throw new Error(`webrpc-test server exited with code ${child.exitCode}`)
      }
      return
    } catch (err) {
      if (child.exitCode !== null) throw err
      await new Promise((r) => setTimeout(r, 50))
    }
  }
  throw new Error(`server at ${url} did not start`)
}

const runWebrpcTest = async (args: string[]) => {
  const child = spawn('webrpc-test', args, { stdio: 'inherit' })
  const [code] = await once(child, 'exit')
  if (code !== 0) {
    throw new Error(`webrpc-test ${args.join(' ')} exited with ${code}`)
  }
}

const withGoPathCaseServer = async (fn: (url: string) => Promise<void>) => {
  const port = await freePort()
  const goServer: ChildProcess = spawn('webrpc-test', ['-server', '-pathcase', `-port=${port}`, '-timeout=10m'], {
    stdio: ['ignore', 'inherit', 'inherit'],
  })
  try {
    const url = `http://127.0.0.1:${port}`
    await waitForServer(url, goServer)
    await fn(url)
  } finally {
    if (goServer.exitCode === null) {
      goServer.kill('SIGKILL')
      await once(goServer, 'exit')
    }
  }
}

const testMixedRestInProcess = async () => {
  const jsonPost = (path: string, body: string) =>
    new Request(`http://127.0.0.1${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body,
    })

  // Unrouted RPC method answers on camelCase path.
  const ok = await servePathCaseRestRpc(pathCaseRestService, null, jsonPost('/v1/pathCaseRest/getUser', '{"id":7}'))
  assert.ok(ok, 'expected camelCase RPC path to match')
  assert.equal(ok.status, 200)
  assert.deepEqual(await ok.json(), { name: 'user-7' })

  // Literal default path does not match.
  const lit = await servePathCaseRestRpc(pathCaseRestService, null, jsonPost('/v1/PathCaseRest/GetUser', '{"id":7}'))
  assert.equal(lit, null)

  // Routed method answers on GET /v1/Users as written.
  const rest = await servePathCaseRestRpc(pathCaseRestService, null, new Request('http://127.0.0.1/v1/Users', { method: 'GET' }))
  assert.ok(rest, 'expected GET /v1/Users to match')
  assert.equal(rest.status, 200)
  assert.deepEqual(await rest.json(), { names: ['alice', 'bob'] })

  // Both spellings of the routed method's default path return null (fall through
  // to any service that owns those paths rather than claiming them with 404).
  const routedCamel = await servePathCaseRestRpc(pathCaseRestService, null, jsonPost('/v1/pathCaseRest/listUsers', '{}'))
  assert.equal(routedCamel, null)
  const routedLiteral = await servePathCaseRestRpc(pathCaseRestService, null, jsonPost('/v1/PathCaseRest/ListUsers', '{}'))
  assert.equal(routedLiteral, null)

  // Unknown method under the transformed prefix returns null (not 405), so a
  // later handler can serve it; a known unrouted RPC method still gets 405.
  const unknownGet = await servePathCaseRestRpc(pathCaseRestService, null, new Request('http://127.0.0.1/v1/pathCaseRest/list', { method: 'GET' }))
  assert.equal(unknownGet, null)
  const knownGet = await servePathCaseRestRpc(pathCaseRestService, null, new Request('http://127.0.0.1/v1/pathCaseRest/getUser', { method: 'GET' }))
  assert.ok(knownGet, 'expected 405 for GET on known unrouted RPC method')
  assert.equal(knownGet.status, 405)
  assert.equal(knownGet.headers.get('Allow'), 'POST')

  // RPC-only service: unknown method under the transformed prefix returns null
  // (not 405), while a known method still gets 405.
  const rpcUnknownGet = await servePathCaseRpc(pathCaseService, null, new Request('http://127.0.0.1/v1/pathCase/status', { method: 'GET' }))
  assert.equal(rpcUnknownGet, null)
  const rpcKnownGet = await servePathCaseRpc(pathCaseService, null, new Request('http://127.0.0.1/v1/pathCase/ping', { method: 'GET' }))
  assert.ok(rpcKnownGet, 'expected 405 for GET on known RPC-only method')
  assert.equal(rpcKnownGet.status, 405)
  assert.equal(rpcKnownGet.headers.get('Allow'), 'POST')
}

const main = async () => {
  console.log('==> TypeScript server (mixed REST + pathcase in-process)')
  await testMixedRestInProcess()
  console.log('    OK')

  const tsServer = createHttpServer((req) => servePathCaseRpc(pathCaseService, null, req))
  tsServer.listen(0, '127.0.0.1')
  await once(tsServer, 'listening')
  const tsAddr = tsServer.address() as import('node:net').AddressInfo

  try {
    await withGoPathCaseServer(async (goUrl) => {
      console.log('==> TypeScript client -> Go server (pathcase)')
      const tsClient = new TsPathCaseClient(goUrl, fetch)
      assert.deepEqual(await tsClient.getUser({ id: 42 }), { name: 'user-42' })
      await tsClient.ping()
      console.log('    OK')

      console.log('==> JavaScript client -> Go server (pathcase)')
      const jsClient = new JsPathCaseClient(goUrl, fetch)
      assert.deepEqual(await jsClient.getUser({ id: 42 }), { name: 'user-42' })
      await jsClient.ping()
      console.log('    OK')
    })

    console.log('==> Go client -> TypeScript server (pathcase)')
    await runWebrpcTest(['-client', '-pathcase', `-url=http://127.0.0.1:${tsAddr.port}`])
    console.log('    OK')

    console.log('==> Go client -> JavaScript server (pathcase)')
    const jsServer = createHttpServer((req) => servePathCaseRpcJs(pathCaseService, null, req))
    jsServer.listen(0, '127.0.0.1')
    await once(jsServer, 'listening')
    const jsAddr = jsServer.address() as import('node:net').AddressInfo
    try {
      const jsBase = `http://127.0.0.1:${jsAddr.port}`
      await runWebrpcTest(['-client', '-pathcase', `-url=${jsBase}`])

      for (const port of [tsAddr.port, jsAddr.port]) {
        const ping = (body: string) => fetch(`http://127.0.0.1:${port}/v1/pathCase/ping`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body,
        })
        for (const body of ['', 'null', '{}']) {
          const response = await ping(body)
          assert.equal(response.status, 200)
          assert.deepEqual(await response.json(), {})
        }
        for (const body of ['5', '[1]', '"x"', 'false']) {
          const response = await ping(body)
          assert.equal(response.status, 400, `Ping(${body})`)
          const error = await response.json()
          assert.equal(error.error, 'WebrpcBadRequest')
          assert.equal(error.cause, 'request data must be a JSON object')
        }
      }
    } finally {
      jsServer.close()
    }
    console.log('    OK')
  } finally {
    tsServer.close()
  }

  console.log('All pathcase web interop tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
