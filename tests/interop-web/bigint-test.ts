// bigint over the wire between the TypeScript and JavaScript clients and servers
// (bigint.ridl): values beyond Number.MAX_SAFE_INTEGER travel as decimal strings
// and come back as BigInt, also inside lists and nested structs.
import assert from 'node:assert/strict'
import { BigIntApi as TsClient, LedgerClientTest, JsonDecode, WebrpcBadResponseError as TsBadResponseError } from './bigintClient.gen'
import { BigIntApiServer, serveBigIntApiRpc, JsonDecode as ServerJsonDecode } from './bigintServer.gen'
// @ts-expect-error generated JS client has no declaration file
import { BigIntApi as JsClient, LedgerClientTest as JsLedgerClientTest, WebrpcBadResponseError as JsBadResponseError } from './bigintClient.gen.mjs'
// @ts-expect-error generated JS server has no declaration file
import { serveBigIntApiRpc as serveBigIntApiRpcJs } from './bigintServer.gen.mjs'

const big = 2n ** 64n + 1n

const service: BigIntApiServer<null> = {
  echo: async (_ctx, req) => {
    // The server reads every declared bigint field as BigInt.
    assert.equal(typeof req.id, 'bigint')
    assert.ok(req.ids.every((id) => typeof id === 'bigint'))
    assert.equal(typeof req.ledger.balance, 'bigint')
    assert.ok(req.ledger.entries.every((e) => typeof e.amount === 'bigint'))
    return req
  },
}

const request = {
  id: big,
  ids: [big, -big, 0n],
  ledger: {
    balance: -big, entries: [{ amount: big, memo: 'a' }, { amount: 1n, memo: 'b' }],
    byKey: { a: big }, grid: [[big, -big]], amounts: [0n, big],
    root: { id: big, leaf: { branch: { id: -big } } },
  },
  note: big * 2n,
}

type Serve = (service: BigIntApiServer<null>, ctx: null, request: Request) => Promise<Response | null>
type Client = new (hostname: string, fetch: typeof globalThis.fetch) => TsClient

const run = async (name: string, Client: Client, serve: Serve) => {
  const fetchLocal: typeof fetch = async (input, init) =>
    (await serve(service, null, new Request(input as string, init))) ?? new Response(null, { status: 404 })
  const client = new Client('http://localhost', fetchLocal)
  assert.deepEqual(await client.echo(request), request, name)
  const { note, ...withoutNote } = request
  assert.deepEqual(await client.echo(withoutNote), withoutNote, `${name}: optional bigint absent`)
  console.log(`    ${name}: OK`)
}

// Both clients reject a response whose bigint values are not decimal
// strings, such as a JSON number that has already lost precision, and a null
// body, as a WebrpcBadResponseError.
const malformedSuite = async (Client: Client, BadResponse: typeof TsBadResponseError) => {
  const respond = (body: string) => new Client('http://localhost', async () => new Response(body, { status: 200 })).echo(request)
  const ledger = { balance: '1', entries: [{ amount: '2', memo: 'a' }] }
  const cases: [string, string][] = [
    [JSON.stringify({ id: '1', ids: [], ledger }).replace('"id":"1"', '"id":18446744073709551617'), 'invalid bigint value: 18446744073709552000'],
    [JSON.stringify({ id: '1', ids: ['1', 2], ledger }), 'invalid bigint value: 2'],
    [JSON.stringify({ id: '1', ids: [], ledger: { ...ledger, balance: null } }), 'invalid bigint value: null'],
    [JSON.stringify({ id: '1', ids: [], ledger: { ...ledger, entries: [{ amount: true, memo: 'a' }] } }), 'invalid bigint value: true'],
    ['null', 'expected a JSON object: response text: null'],
    ...[{ byKey: { x: null } }, { grid: [[null]] }, { amounts: [null] }, { root: { id: '0', leaf: { branch: { id: null } } } }].map(
      patch => [JSON.stringify({ id: '1', ids: [], ledger: { ...ledger, ...patch } }), 'invalid bigint value: null'] as [string, string],
    ),
    // A required bigint output that is null is a bad response.
    [JSON.stringify({ id: null, ids: [], ledger }), 'invalid bigint value: null'],
  ]
  for (const [body, cause] of cases) {
    await assert.rejects(respond(body), (err: any) => {
      assert.ok(err instanceof BadResponse, `${body}: ${err}`)
      assert.equal(err.cause, cause)
      return true
    })
  }
  // An optional bigint output may be null.
  const withNullNote = await respond(JSON.stringify({ id: '1', ids: [], ledger, note: null }))
  assert.equal(withNullNote.note, null)
}

// Exercise the wire input directly so client-side conversion cannot mask a server bug.
const serverShapes = async () => {
  const post = (ledger: object) => serveBigIntApiRpc({
    echo: async (_ctx, req) => {
      assert.equal(req.ledger.byKey?.a, big)
      assert.equal(req.ledger.grid?.[0]?.[0], -big)
      assert.equal(req.ledger.amounts?.[0], big)
      assert.equal(req.ledger.root?.leaf?.branch?.id, big)
      return req
    },
  }, null, new Request('http://localhost/rpc/BigIntApi/Echo', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id: '0', ids: [], ledger }),
  }))
  const amount = String(big)
  const valid = {
    balance: '0',
    entries: [],
    byKey: { a: amount },
    grid: [[String(-big)]],
    amounts: [amount],
    counts: { n: 1 },
    root: { id: '1', leaf: { branch: { id: amount } } },
  }
  const ok = await post(valid)
  assert.ok(ok)
  assert.equal(ok.status, 200)
  assert.deepEqual((await ok.json()).ledger, valid)
  for (const patch of [
    { byKey: { a: 1 } },
    { grid: [['wrong']] },
    { amounts: ['wrong'] },
    { counts: { n: 'wrong' } },
    { root: { id: '1', leaf: { branch: { id: 'wrong' } } } },
  ]) {
    const bad = await post({ ...valid, ...patch })
    assert.ok(bad)
    assert.equal(bad.status, 400, JSON.stringify(patch))
    assert.equal((await bad.json()).error, 'WebrpcBadRequest')
  }
}

const frozenInputs = () => {
  // Decoding never writes to its input: a struct decodes into a new object, and a
  // list or map is copied when one of its elements changes.
  const upload = Object.freeze({ data: new File(['test'], 'test.txt') })
  const decodedUpload = JsonDecode(upload, 'UploadRequest')
  assert.notEqual(decodedUpload, upload)
  assert.equal(decodedUpload.data, upload.data)

  const entry = Object.freeze({ amount: big, memo: 'unchanged' })
  const ledger = Object.freeze({
    balance: big, entries: Object.freeze([entry]), byKey: Object.freeze({ first: big }),
  })
  assert.deepEqual(JsonDecode(ledger, 'Ledger'), ledger)

  const wireEntry = { amount: String(big), memo: 'unchanged' }
  Object.defineProperty(wireEntry, 'memo', { writable: false })
  assert.deepEqual(JsonDecode(wireEntry, 'Entry'), entry)
  assert.equal(wireEntry.amount, String(big))
}

const otherResponsePaths = async () => {
  const respond = (body: string) => new LedgerClientTest('http://localhost', async () => new Response(body))
  const client = respond(JSON.stringify({ total: String(big) }))
  assert.deepEqual(await client.total(), { total: big })
  assert.deepEqual(await client.upload({ data: new File(['one'], 'a') }), { total: big })
  assert.deepEqual(JsonDecode('{"balance":"42","entries":[]}', 'Ledger'), { balance: 42n, entries: [] })
  assert.deepEqual(JsonDecode('["42"]', 'Amounts'), [42n])
  assert.deepEqual(JsonDecode('{"id":"42"}', 'EchoResponse'), { id: 42n })
  // A server-only build decodes a method's request and response shapes too.
  assert.deepEqual(ServerJsonDecode('{"id":"42","rogue":1}', 'EchoRequest'), { id: 42n })
  assert.deepEqual(ServerJsonDecode('{"id":"42"}', 'EchoResponse'), { id: 42n })

  const ledger = { balance: '2', entries: [], amounts: [String(big)] }
  const lines = [
    { id: '42', ledger }, { id: String(big), ledger: { ...ledger, amounts: [null] } }, { id: '77', ledger },
  ].map(v => JSON.stringify(v) + '\n').join('')
  const messages: unknown[] = []
  const errors: unknown[] = []
  await respond(lines).watch({ onMessage: m => messages.push(m), onError: err => errors.push(err) }).closed
  assert.deepEqual(messages, [{ id: 42n, ledger: { balance: 2n, entries: [], amounts: [big] } }])
  assert.equal(errors.length, 1)
  const err = errors[0]
  assert.ok(err instanceof TsBadResponseError)
  assert.equal(err.cause, 'invalid bigint value: null')

  const followed: unknown[] = []
  await respond(JSON.stringify(ledger) + '\n').follow(request.ledger, {
    onMessage: m => followed.push(m), onError: e => { throw e },
  }).closed
  assert.deepEqual(followed, [{ balance: 2n, entries: [], amounts: [big] }])
}

const queryKeys = () => {
  // A query key holds the request as given, undeclared keys too, whether it comes
  // from queryKey or from queryOptions, so both find the same cache entry.
  const req = { ...request, extra: 1, ledger: { ...request.ledger, extra: 2 } }
  for (const Client of [TsClient, JsClient]) {
    const client = new Client('http://localhost', fetch)
    assert.deepEqual(client.queryOptions.echo(req).queryKey, client.queryKey.echo(req))
    assert.equal((client.queryKey.echo(req)[2] as any).ledger.extra, 2)
  }
}

const typedQueries = async () => {
  // queryOptions keys a request by its JSON form, but calls the method with typed
  // values: a wrapped method sees BigInt, as its signature promises.
  for (const Client of [TsClient, JsClient]) {
    const client: any = new Client('http://localhost', async (input: RequestInfo | URL, init?: RequestInit) =>
      (await serveBigIntApiRpc(service, null, new Request(input, init))) ?? new Response(null, { status: 404 }))
    const echo = client.echo
    const seen: string[] = []
    client.echo = (req: any, ...rest: unknown[]) => {
      seen.push(typeof req.id, typeof req.ids[0], typeof req.ledger.balance, typeof req.ledger.entries[0].amount)
      return echo(req, ...rest)
    }
    const options = client.queryOptions.echo(request)
    assert.equal(options.queryKey[2].id, String(big))
    assert.deepEqual(await options.queryFn({ signal: new AbortController().signal }), request)
    assert.deepEqual(seen, ['bigint', 'bigint', 'bigint', 'bigint'])
  }
}

const unencodable = () => {
  // A request whose toJSON returns undefined has no JSON encoding: in a schema with
  // bigint and any values, its key and queryOptions' copy keep it as it is.
  const req = { value: 1, toJSON: () => undefined }
  for (const Client of [LedgerClientTest, JsLedgerClientTest]) {
    const client = new Client('http://localhost', fetch)
    assert.equal(client.queryKey.tag(req)[2], req)
    assert.deepEqual(client.queryOptions.tag(req).queryKey, client.queryKey.tag(req))
  }
}

const main = async () => {
  frozenInputs()
  unencodable()
  queryKeys()
  await typedQueries()
  await serverShapes()
  await run('TypeScript client -> TypeScript server', TsClient, serveBigIntApiRpc)
  await run('JavaScript client -> TypeScript server', JsClient, serveBigIntApiRpc)
  await run('TypeScript client -> JavaScript server', TsClient, serveBigIntApiRpcJs)
  await run('JavaScript client -> JavaScript server', JsClient, serveBigIntApiRpcJs)
  await malformedSuite(TsClient, TsBadResponseError)
  await malformedSuite(JsClient, JsBadResponseError)
  await otherResponsePaths()
  console.log('All bigint interop tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
