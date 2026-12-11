// A JSON schema can declare what RIDL can't: a succinct method without an input,
// without an output, or without both. The generated TypeScript client and server
// must compile and work for them.
import assert from 'node:assert/strict'

import { Succinct, WebrpcBadResponseError, serveSuccinctRpc, type SuccinctServer } from './succinct.gen'

const fired: number[] = []
const service: SuccinctServer<null> = {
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
