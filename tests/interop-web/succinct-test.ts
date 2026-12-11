// A JSON schema can declare what RIDL can't: a succinct method without an input,
// without an output, or without both. The generated TypeScript client and server
// must compile and work for them.
import assert from 'node:assert/strict'

import { Succinct, WebrpcBadResponseError, serveSuccinctRpc, type SuccinctServer } from './succinct.gen'
// @ts-expect-error generated JS client has no declaration file
import { Succinct as JsSuccinct } from './succinct.gen.mjs'

const fired: number[] = []
const service: SuccinctServer<null> = {
  text: async (_ctx, s) => s,
  bytes: async (_ctx, bytes) => bytes,
  wide: async (_ctx, n) => n,
  anyValue: async (_ctx, v) => v,
  fire: async (_ctx, req) => {
    fired.push(req.n)
    return {}
  },
  poll: async () => ({ n: 7 }),
  ping: async () => ({}),
  count: async () => 5,
  export: async () => new Blob(['exported']),
}

const bodies: string[] = []
const client = new Succinct('http://localhost', async (input, init) => {
  bodies.push(String(init?.body))
  return (await serveSuccinctRpc(service, null, new Request(input, init))) ?? new Response(null, { status: 404 })
})

const main = async () => {
  console.log('==> TypeScript client -> TypeScript server (succinct methods without an input or an output)')
  // No output: the result is {}.
  assert.deepEqual(await client.fire({ n: 3 }), {})
  assert.deepEqual(fired, [3])
  // No input: the method takes no request, and sends {}.
  assert.deepEqual(await client.poll(), { n: 7 })
  assert.deepEqual(await client.ping(), {})
  assert.deepEqual(bodies, ['{"n":3}', '{}', '{}'])
  assert.equal(await (await (await client.export()).blob()).text(), 'exported')

  // A succinct output can be a scalar: the body is the value itself.
  const count: number = await client.count()
  assert.equal(count, 5)

  for (const s of ['hello', '42', 'null', '']) assert.equal(await client.text(s), s)
  assert.equal(await client.bytes('AQID'), 'AQID')
  assert.equal(await client.wide(Number.MAX_SAFE_INTEGER), Number.MAX_SAFE_INTEGER)
  // This schema has no declared bigint. An any value follows the same JSON rules in a key and on the wire.
  const any = { nested: [9007199254740993n] }
  const encoded = { nested: ['9007199254740993'] }
  assert.deepEqual(client.queryKey.anyValue(any)[2], encoded)
  const options = client.queryOptions.anyValue(any)
  any.nested[0] = 0n
  assert.deepEqual(options.queryKey[2], encoded)
  assert.deepEqual(await options.queryFn({ signal: new AbortController().signal }), encoded)
  assert.deepEqual(await client.anyValue(7n), '7')
  // undefined has no JSON encoding: queryOptions keeps it undefined, and its key
  // and request are a direct call's.
  const serve = async (input: RequestInfo | URL, init?: RequestInit) =>
    (await serveSuccinctRpc(service, null, new Request(input, init))) ?? new Response(null, { status: 404 })
  const settle = (p: Promise<unknown>) => p.then((v) => ({ v }), (e) => ({ e: e?.name }))
  for (const [label, c] of [['TypeScript', client], ['JavaScript', new JsSuccinct('http://localhost', serve)]] as const) {
    const undef = c.queryOptions.anyValue(undefined)
    assert.deepEqual(undef.queryKey, c.queryKey.anyValue(undefined), `${label}: undefined key`)
    assert.deepEqual(await settle(undef.queryFn({ signal: new AbortController().signal })), await settle(c.anyValue(undefined)), `${label}: undefined request`)
  }

  // Only a method with a succinct output passes its body through. Without an output the
  // result is typed {}, so a body that is no JSON object is a bad response.
  for (const body of ['null', '5', '[]']) {
    const odd = new Succinct('http://localhost', async () => new Response(body))
    for (const call of [() => odd.ping(), () => odd.fire({ n: 1 })]) {
      await assert.rejects(call(), (err: any) =>
        err instanceof WebrpcBadResponseError && err.cause === `expected a JSON object: response text: ${body}`)
    }
  }
  assert.deepEqual(await new Succinct('http://localhost', async () => new Response('')).ping(), {})

  // The TanStack Query helpers exist for them too.
  assert.deepEqual(client.queryKey.fire({ n: 3 }), ['Succinct', 'fire', { n: 3 }])
  assert.deepEqual(client.queryKey.poll(), ['Succinct', 'poll'])
  assert.deepEqual(await client.mutationOptions.fire().mutationFn({ n: 4 }), {})
  assert.deepEqual(await client.queryOptions.poll().queryFn({ signal: new AbortController().signal }), { n: 7 })
  console.log('    OK')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
