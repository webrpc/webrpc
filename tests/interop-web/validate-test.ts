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
import { serveValidateAliasesRpc } from './validateAliases.gen'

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
}

const post = async (method: string, body: object): Promise<Response> => {
  const request = new Request(`http://localhost/rpc/Validate/${method}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  const response = await serveValidateRpc(service, null, request)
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

const main = async () => {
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

  // Non-struct aliases (bigint, null) keep the always-true validator.
  const aliasPost = async (method: string, body: object): Promise<number> => {
    const req = new Request(`http://localhost/rpc/ValidateAliases/${method}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    const res = await serveValidateAliasesRpc(
      { withAmount: async () => ({ ok: true }), withNothing: async () => ({ ok: true }) },
      null,
      req,
    )
    return res!.status
  }
  assert.equal(await aliasPost('WithAmount', { amount: '42' }), 200, 'bigint alias accepts string')
  assert.equal(await aliasPost('WithNothing', { nothing: null }), 200, 'null alias accepts null')

  // Go client -> TypeScript server RPC with optional args (nil and explicit null).
  const tsServer = http.createServer(async (req, res) => {
    const headers = new Headers()
    for (const [k, v] of Object.entries(req.headers)) {
      if (v !== undefined) headers.set(k, Array.isArray(v) ? v.join(', ') : v)
    }
    const webReq = new Request(`http://${req.headers.host || 'localhost'}${req.url || '/'}`, {
      method: req.method,
      headers,
      body: Readable.toWeb(req) as unknown as BodyInit,
      duplex: 'half',
    } as RequestInit)
    const response = await serveValidateRpc(service, null, webReq)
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

  // JavaScript server: optional args absent/null accepted & normalized; required map rejects null/array.
  // eslint-disable-next-line @typescript-eslint/ban-ts-comment
  // @ts-ignore generated JS module has no .d.ts
  const { createValidateApp } = await import('./validate.gen.mjs')
  const jsApp = createValidateApp({
    Optional: async ({ opt, item }: { req: string; opt?: string; item?: { id: number; note?: string } }) => {
      assert.notEqual(opt, null, 'JS server optional arg null must be normalized to undefined')
      assert.notEqual(item, null, 'JS server optional struct arg null must be normalized to undefined')
      return { hasOpt: opt !== undefined, hasItem: item !== undefined, hasNote: item?.note !== undefined }
    },
    WithMap: async () => ({ ok: true }),
    WithStruct: async () => ({ ok: true }),
    WithBytes: async () => ({ ok: true }),
  })
  const jsServer = jsApp.listen(0, '127.0.0.1')
  await once(jsServer, 'listening')
  const jsAddr = jsServer.address() as import('node:net').AddressInfo
  try {
    const json = { 'Content-Type': 'application/json' }
    const jsUrl = `http://127.0.0.1:${jsAddr.port}/rpc/Validate/Optional`
    const jsNull = await fetch(jsUrl, { method: 'POST', headers: json, body: JSON.stringify({ req: 'hi', opt: null, item: null }) })
    assert.equal(jsNull.status, 200, 'JS server accepts null optional args')
    assert.deepEqual(await jsNull.json(), { hasOpt: false, hasItem: false, hasNote: false })

    const jsAbsent = await fetch(jsUrl, { method: 'POST', headers: json, body: JSON.stringify({ req: 'hi' }) })
    assert.equal(jsAbsent.status, 200, 'JS server accepts absent optional args')
    assert.deepEqual(await jsAbsent.json(), { hasOpt: false, hasItem: false, hasNote: false })

    const jsBad = await fetch(jsUrl, { method: 'POST', headers: json, body: JSON.stringify({ req: 'hi', opt: 123 }) })
    assert.equal(jsBad.status, 400, 'JS server rejects wrong type on optional arg')

    const jsReqNull = await fetch(jsUrl, { method: 'POST', headers: json, body: JSON.stringify({ req: null }) })
    assert.equal(jsReqNull.status, 400, 'JS server rejects null on required arg')

    const jsMapUrl = `http://127.0.0.1:${jsAddr.port}/rpc/Validate/WithMap`
    assert.equal((await fetch(jsMapUrl, { method: 'POST', headers: json, body: JSON.stringify({ meta: { a: 'b' } }) })).status, 200, 'JS server accepts valid required map arg')
    assert.equal((await fetch(jsMapUrl, { method: 'POST', headers: json, body: JSON.stringify({ meta: null }) })).status, 400, 'JS server rejects null required map arg')
    assert.equal((await fetch(jsMapUrl, { method: 'POST', headers: json, body: JSON.stringify({ meta: [] }) })).status, 400, 'JS server rejects array required map arg')

    const jsStructUrl = `http://127.0.0.1:${jsAddr.port}/rpc/Validate/WithStruct`
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: { id: 2 } }) })).status, 200, 'JS server accepts struct and struct-alias args')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: { id: 2 }, tags: ['a'], kind: 'USER', extra: 42 }) })).status, 200, 'JS server accepts list, enum, and any args')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: null, aliased: { id: 2 } }) })).status, 400, 'JS server rejects null required struct arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: 'bad', aliased: { id: 2 } }) })).status, 400, 'JS server rejects string for required struct arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: [], aliased: { id: 2 } }) })).status, 400, 'JS server rejects array for required struct arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: null }) })).status, 400, 'JS server rejects null required struct-alias arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: 'bad' }) })).status, 400, 'JS server rejects string for required struct-alias arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: { id: 2 }, tags: 'bad' }) })).status, 400, 'JS server rejects non-array for list arg')
    assert.equal((await fetch(jsStructUrl, { method: 'POST', headers: json, body: JSON.stringify({ item: { id: 1 }, aliased: { id: 2 }, kind: 123 }) })).status, 400, 'JS server rejects non-string for enum arg')

    const jsBytesUrl = `http://127.0.0.1:${jsAddr.port}/rpc/Validate/WithBytes`
    assert.equal((await fetch(jsBytesUrl, { method: 'POST', headers: json, body: JSON.stringify({ raw: 'AQI=', octets: 'AQI=', one: 42 }) })).status, 200, 'JS server accepts []uint8, []Octet as base64 strings and scalar Octet as number')
    assert.equal((await fetch(jsBytesUrl, { method: 'POST', headers: json, body: JSON.stringify({ raw: [1, 2], octets: [1, 2], one: 42 }) })).status, 200, 'JS server accepts []uint8, []Octet as number arrays')
    assert.equal((await fetch(jsBytesUrl, { method: 'POST', headers: json, body: JSON.stringify({ raw: 123, octets: 'AQI=', one: 42 }) })).status, 400, 'JS server rejects number for []uint8')
    assert.equal((await fetch(jsBytesUrl, { method: 'POST', headers: json, body: JSON.stringify({ raw: 'AQI=', octets: {}, one: 42 }) })).status, 400, 'JS server rejects object for []Octet')
    assert.equal((await fetch(jsBytesUrl, { method: 'POST', headers: json, body: JSON.stringify({ raw: 'AQI=', octets: 'AQI=', one: '42' }) })).status, 400, 'JS server rejects string for scalar Octet')
  } finally {
    jsServer.close()
  }

  console.log('All request validation tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
