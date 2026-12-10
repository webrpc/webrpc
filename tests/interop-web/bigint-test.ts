// bigint over the wire between the TypeScript and JavaScript clients and servers
// (bigint.ridl): values beyond Number.MAX_SAFE_INTEGER travel as decimal strings
// and come back as BigInt, also inside lists and nested structs.
import assert from 'node:assert/strict'
import { BigIntApi as TsClient } from './bigintClient.gen'
import { BigIntApiServer, serveBigIntApiRpc } from './bigintServer.gen'
// @ts-expect-error generated JS client has no declaration file
import { BigIntApi as JsClient, WebrpcBadResponseError as JsBadResponseError } from './bigintClient.gen.mjs'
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
  ledger: { balance: -big, entries: [{ amount: big, memo: 'a' }, { amount: 1n, memo: 'b' }] },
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

// The JavaScript client rejects a response whose bigint values are not decimal
// strings, such as a JSON number that has already lost precision, and a null
// body, as a WebrpcBadResponseError.
const malformedSuite = async () => {
  const respond = (body: string) => new JsClient('http://localhost', async () => new Response(body, { status: 200 })).echo(request)
  const ledger = { balance: '1', entries: [{ amount: '2', memo: 'a' }] }
  const cases: [string, string][] = [
    [JSON.stringify({ id: '1', ids: [], ledger }).replace('"id":"1"', '"id":18446744073709551617'), 'invalid bigint value: 18446744073709552000'],
    [JSON.stringify({ id: '1', ids: ['1', 2], ledger }), 'invalid bigint value: 2'],
    [JSON.stringify({ id: '1', ids: [], ledger: { ...ledger, balance: null } }), 'invalid bigint value: null'],
    [JSON.stringify({ id: '1', ids: [], ledger: { ...ledger, entries: [{ amount: true, memo: 'a' }] } }), 'invalid bigint value: true'],
    ['null', 'expected a JSON object: response text: null'],
    // A required bigint output that is null is a bad response.
    [JSON.stringify({ id: null, ids: [], ledger }), 'invalid bigint value: null'],
  ]
  for (const [body, cause] of cases) {
    await assert.rejects(respond(body), (err: any) => {
      assert.ok(err instanceof JsBadResponseError, `${body}: ${err}`)
      assert.equal(err.cause, cause)
      return true
    })
  }
  // An optional bigint output may be null.
  const withNullNote = await respond(JSON.stringify({ id: '1', ids: [], ledger, note: null }))
  assert.equal(withNullNote.note, null)
  console.log('    JavaScript client: malformed bigint responses rejected')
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

const main = async () => {
  await serverShapes()
  await run('TypeScript client -> TypeScript server', TsClient, serveBigIntApiRpc)
  await run('JavaScript client -> TypeScript server', JsClient, serveBigIntApiRpc)
  await run('TypeScript client -> JavaScript server', TsClient, serveBigIntApiRpcJs)
  await run('JavaScript client -> JavaScript server', JsClient, serveBigIntApiRpcJs)
  await malformedSuite()
  console.log('All bigint interop tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
