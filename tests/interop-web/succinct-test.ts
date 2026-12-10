// A JSON schema can declare what RIDL can't: a succinct method without an input,
// without an output, or without both. The generated TypeScript client and server
// must compile and work for them.
import assert from 'node:assert/strict'

import { Succinct, serveSuccinctRpc, type SuccinctServer } from './succinct.gen'

const fired: number[] = []
const service: SuccinctServer<null> = {
  fire: async (_ctx, req) => {
    fired.push(req.n)
    return {}
  },
  poll: async () => ({ n: 7 }),
  ping: async () => ({}),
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
