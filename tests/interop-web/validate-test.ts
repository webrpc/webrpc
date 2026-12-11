// Request validation of the generated TypeScript and JavaScript servers (validate.ridl):
// valid requests reach the service, invalid ones are rejected with HTTP 400,
// and explicit null for optional arguments or optional struct fields is treated as absent.
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import http from 'node:http'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { ValidateServer, serveValidateRpc } from './validate.gen'
import { ValidateAliases, serveValidateAliasesRpc, type ValidateAliasesServer } from './validateAliases.gen'

const service: ValidateServer<null> = {
  check: async () => ({ ok: true }),
  optional: async (_ctx, { opt, item, aliased }) => {
    assert.notEqual(opt, null, 'optional arg null must be normalized to undefined')
    assert.notEqual(item, null, 'optional struct arg null must be normalized to undefined')
    assert.notEqual(aliased, null, 'optional aliased struct arg null must be normalized to undefined')
    if (item !== undefined) {
      assert.notEqual(item.note, null, 'optional struct field null must be normalized to undefined')
    }
    if (aliased !== undefined) {
      assert.notEqual(aliased.note, null, 'optional aliased struct field null must be normalized to undefined')
    }
    return {
      hasOpt: opt !== undefined,
      hasItem: item !== undefined,
      hasNote: item?.note !== undefined || aliased?.note !== undefined,
    }
  },
  withMap: async () => ({ ok: true }),
  withStruct: async () => ({ ok: true }),
  withBytes: async () => ({ ok: true }),
  nestedBytes: async (_ctx, { byName, batches }) => {
    assert.equal(byName.one, 'AP8=')
    assert.deepEqual(batches, ['AP8=', ''])
    return { ok: true }
  },
}

// serve is the server under test: TypeScript first, then JavaScript.
let serve: (request: Request) => Promise<Response | null> = (request) => serveValidateRpc(service, null, request)

// createHttpServer serves a web-standard handler on node:http.
const createHttpServer = (handle: (request: Request) => Promise<Response | null>): http.Server =>
  http.createServer(async (req, res) => {
    const headers = new Headers()
    for (const [k, v] of Object.entries(req.headers)) {
      if (v !== undefined) headers.set(k, Array.isArray(v) ? v.join(', ') : v)
    }
    const webReq = new Request(`http://${req.headers.host || 'localhost'}${req.url || '/'}`, {
      method: req.method,
      headers,
      body: req.method === 'GET' || req.method === 'HEAD' ? undefined : Readable.toWeb(req) as unknown as BodyInit,
      duplex: 'half',
    } as RequestInit)
    const response = await handle(webReq)
    if (!response) {
      res.writeHead(404)
      res.end()
      return
    }
    const outHeaders: Record<string, string> = {}
    response.headers.forEach((v, k) => { outHeaders[k] = v })
    res.writeHead(response.status, outHeaders)
    if (response.body) {
      await pipeline(Readable.fromWeb(response.body as unknown as import('node:stream/web').ReadableStream), res)
    } else {
      res.end()
    }
  })

const post = async (method: string, body: object): Promise<Response> => {
  const request = new Request(`http://localhost/rpc/Validate/${method}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  const response = await serve(request)
  assert.ok(response, `expected response for ${method}`)
  return response
}

const check = async (body: object): Promise<number> => (await post('Check', body)).status

const valid = {
  kinds: ['USER', 'ADMIN'],
  tiers: ['free', 'pro'],
  matrix: [['a', 'b'], []],
  maps: [{ a: 'b' }, {}],
  items: [{ id: 1 }],
  anything: { a: [1, 'b'] },
}

const tableSuite = async () => {
  assert.equal(await check(valid), 200, 'valid request')
  assert.equal(await check({ ...valid, items: [{ id: 1, note: null }] }), 200, 'null optional struct field')

  const invalid: { [name: string]: object } = {
    'int enum by field name, not its + json wire value': { ...valid, kinds: ['Admin'] },
    'string enum by field name, not its value': { ...valid, tiers: ['Pro'] },
    'number in a nested string array': { ...valid, matrix: [['a', 1]] },
    'string in an array of maps': { ...valid, maps: ['a'] },
    'null in an array of maps': { ...valid, maps: [null] },
    'array in an array of maps': { ...valid, maps: [[]] },
    'invalid struct in an array': { ...valid, items: [{ id: 'one' }] },
    'null required struct field': { ...valid, items: [{ id: null }] },
    'null struct element in required array': { ...valid, items: [null] },
    'wrong type for optional struct field': { ...valid, items: [{ id: 1, note: 123 }] },
  }
  for (const [name, body] of Object.entries(invalid)) {
    assert.equal(await check(body), 400, name)
  }

  // Optional args: absent, null, aliased struct with null field, and populated.
  const optAbsent = await post('Optional', { req: 'hi' })
  assert.equal(optAbsent.status, 200, 'absent optional args')
  assert.deepEqual(await optAbsent.json(), { hasOpt: false, hasItem: false, hasNote: false })

  const optNull = await post('Optional', { req: 'hi', opt: null, item: null, aliased: null })
  assert.equal(optNull.status, 200, 'explicit null optional args')
  assert.deepEqual(await optNull.json(), { hasOpt: false, hasItem: false, hasNote: false })

  const optFieldNull = await post('Optional', { req: 'hi', opt: null, item: { id: 7, note: null } })
  assert.equal(optFieldNull.status, 200, 'explicit null optional struct field')
  assert.deepEqual(await optFieldNull.json(), { hasOpt: false, hasItem: true, hasNote: false })

  const optAliasedNull = await post('Optional', { req: 'hi', aliased: { id: 7, note: null } })
  assert.equal(optAliasedNull.status, 200, 'explicit null optional field inside aliased struct')
  assert.deepEqual(await optAliasedNull.json(), { hasOpt: false, hasItem: false, hasNote: false })

  const optPopulated = await post('Optional', { req: 'hi', opt: 'v', item: { id: 7, note: 'n' } })
  assert.equal(optPopulated.status, 200, 'populated optional args')
  assert.deepEqual(await optPopulated.json(), { hasOpt: true, hasItem: true, hasNote: true })

  // Required args, aliased struct validation, and wrong types on optional args still fail with 400.
  assert.equal((await post('Optional', {})).status, 400, 'missing required arg')
  assert.equal((await post('Optional', { req: null })).status, 400, 'null required arg')
  assert.equal((await post('Optional', { req: 'hi', opt: 123 })).status, 400, 'wrong type optional arg')
  assert.equal((await post('Optional', { req: 'hi', item: 'bad' })).status, 400, 'wrong type optional struct arg')
  assert.equal((await post('Optional', { req: 'hi', item: { id: 7, note: 123 } })).status, 400, 'wrong type optional struct field')
  assert.equal((await post('Optional', { req: 'hi', aliased: { id: 'bad' } })).status, 400, 'invalid field inside aliased struct')
  assert.equal((await post('Optional', { req: 'hi', aliased: { id: 7, note: 123 } })).status, 400, 'wrong type optional field inside aliased struct')

  // Required map arg rejects null and arrays.
  assert.equal((await post('WithMap', { meta: { a: 'b' } })).status, 200, 'valid required map arg')
  assert.equal((await post('WithMap', { meta: null })).status, 400, 'null required map arg')
  assert.equal((await post('WithMap', { meta: [] })).status, 400, 'array for required map arg')

}

const largeByteList = async () => {
  // Choose a length that encodes to exactly eight MiB of base64 with one trailing =.
  const raw = Buffer.alloc(6 * 1024 * 1024 - 1, 0xff).toString('base64')
  const body = JSON.stringify({ raw, octets: '', one: 0 })
  const request = new Request('http://localhost/rpc/Validate/WithBytes', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body,
  })
  const handle: (req: Request, options: { maxBodySize: number }) => Promise<Response | null> =
    serveValidateRpc.bind(null, { ...service, withBytes: async (_ctx, args) => ({ ok: args.raw === raw }) }, null)
  const response = await handle(request, { maxBodySize: Buffer.byteLength(body) })
  assert.equal(response?.status, 200)
  assert.deepEqual(await response.json(), { ok: true })
}

const main = async () => {
  await tableSuite()
  await largeByteList()
  for (const value of ['!!==', 'AAA', 'A=AA', 'A===', ['bad'], {}, 7]) {
    const res = await post('NestedBytes', { byName: { one: value }, batches: [] })
    assert.equal(res.status, 400)
    assert.equal((await res.json()).error, 'WebrpcBadRequest')
  }

  // Alias arguments follow the wire rules of their underlying type.
  const aliasService: ValidateAliasesServer = {
    withAmount: async (_ctx, { amount }) => {
      assert.equal(typeof amount, 'bigint')
      return { amount }
    },
    withNothing: async () => ({ ok: true }),
  }
  const aliases = new ValidateAliases('http://localhost', async (url, init) => {
    const response = await serveValidateAliasesRpc(aliasService, null, new Request(url, init))
    assert.ok(response)
    return response
  })
  const amount = 9007199254740993n
  assert.deepEqual(await aliases.withAmount({ amount }), { amount })

  const aliasPost = async (method: string, body: object): Promise<number> => {
    const req = new Request(`http://localhost/rpc/ValidateAliases/${method}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    const res = await serveValidateAliasesRpc(
      aliasService,
      null,
      req,
    )
    return res!.status
  }
  assert.equal(await aliasPost('WithAmount', { amount: '42' }), 200, 'bigint alias accepts string')
  assert.equal(await aliasPost('WithNothing', { nothing: null }), 200, 'null alias accepts null')

  assert.equal(await aliasPost('WithNothing', { nothing: 1 }), 400, 'null alias rejects a number')
  assert.equal(await aliasPost('WithAmount', { amount: '0x10' }), 400, 'bigint alias requires decimal')

  // Go client -> TypeScript server RPC with optional args (nil and explicit null).
  const tsServer = createHttpServer((request) => serveValidateRpc(service, null, request))
  tsServer.listen(0, '127.0.0.1')
  await once(tsServer, 'listening')
  const addr = tsServer.address() as import('node:net').AddressInfo
  try {
    const child = spawn('go', ['run', './validateclient', `-url=http://127.0.0.1:${addr.port}`], { stdio: 'inherit' })
    const [code] = await once(child, 'exit')
    assert.equal(code, 0, 'Go client -> TypeScript server RPC optional nil test failed')
  } finally {
    tsServer.close()
  }

  // JavaScript server: the same table in-process, then the Go client over HTTP.
  // @ts-expect-error generated JS server has no declaration file
  const { serveValidateRpc: serveValidateRpcJs } = await import('./validate.gen.mjs')
  serve = (request) => serveValidateRpcJs(service, null, request)
  await tableSuite()

  // Struct, list, enum and byte-list arguments (#655): a list of bytes, also
  // through an alias, is a base64 string or an array of numbers, as in Go.
  {
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: { id: 2 } })).status, 200, 'accepts struct and struct-alias args')
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: { id: 2 }, tags: ['a'], kind: 'USER', extra: 42 })).status, 200, 'accepts list, enum, and any args')
    assert.equal((await post('WithStruct', { item: null, aliased: { id: 2 } })).status, 400, 'rejects null required struct arg')
    assert.equal((await post('WithStruct', { item: 'bad', aliased: { id: 2 } })).status, 400, 'rejects string for required struct arg')
    assert.equal((await post('WithStruct', { item: [], aliased: { id: 2 } })).status, 400, 'rejects array for required struct arg')
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: null })).status, 400, 'rejects null required struct-alias arg')
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: 'bad' })).status, 400, 'rejects string for required struct-alias arg')
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: { id: 2 }, tags: 'bad' })).status, 400, 'rejects non-array for list arg')
    assert.equal((await post('WithStruct', { item: { id: 1 }, aliased: { id: 2 }, kind: 123 })).status, 400, 'rejects non-string for enum arg')
    assert.equal((await post('WithBytes', { raw: 'AQI=', octets: 'AQI=', one: 42 })).status, 200, 'accepts []uint8, []Octet as base64 strings and scalar Octet as number')
    assert.equal((await post('WithBytes', { raw: [1, 2], octets: [1, 2], one: 42 })).status, 200, 'accepts []uint8, []Octet as number arrays')
    assert.equal((await post('WithBytes', { raw: 123, octets: 'AQI=', one: 42 })).status, 400, 'rejects number for []uint8')
    assert.equal((await post('WithBytes', { raw: 'AQI=', octets: {}, one: 42 })).status, 400, 'rejects object for []Octet')
    assert.equal((await post('WithBytes', { raw: 'AQI=', octets: 'AQI=', one: '42' })).status, 400, 'rejects string for scalar Octet')
    // A base64 string is checked as Go's standard encoding reads it: padded, in
    // its alphabet, with CR and LF ignored.
    for (const bad of ['!!==', 'AAA', 'A=AA', 'A===']) {
      assert.equal((await post('WithBytes', { raw: bad, octets: 'AQI=', one: 42 })).status, 400, `rejects ${bad} for []uint8`)
      assert.equal((await post('WithBytes', { raw: 'AQI=', octets: bad, one: 42 })).status, 400, `rejects ${bad} for []Octet`)
    }
    assert.equal((await post('WithBytes', { raw: 'AQ\r\nI=', octets: '', one: 42 })).status, 200, 'accepts CR, LF and an empty string')
    // A long string is checked without a deep stack: 8 MiB of base64, one trailing =.
    const raw = Buffer.alloc(6 * 1024 * 1024 - 1, 0xff).toString('base64')
    const body = JSON.stringify({ raw, octets: '', one: 0 })
    const large = await serveValidateRpcJs({ ...service, withBytes: async (_ctx: null, args: { raw: string }) => ({ ok: args.raw === raw }) }, null,
      new Request('http://localhost/rpc/Validate/WithBytes', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body }),
      { maxBodySize: Buffer.byteLength(body) })
    assert.equal(large.status, 200)
    assert.deepEqual(await large.json(), { ok: true })
  }

  const jsServer = createHttpServer(serve)
  jsServer.listen(0, '127.0.0.1')
  await once(jsServer, 'listening')
  const jsAddr = jsServer.address() as import('node:net').AddressInfo
  try {
    const child = spawn('go', ['run', './validateclient', `-url=http://127.0.0.1:${jsAddr.port}`], { stdio: 'inherit' })
    const [code] = await once(child, 'exit')
    assert.equal(code, 0, 'Go client -> JavaScript server RPC optional nil test failed')
  } finally {
    jsServer.close()
  }

  console.log('All request validation tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
