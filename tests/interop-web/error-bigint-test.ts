// Error global fields and details carry bigint like struct fields do (error-bigint.ridl):
// the server sends decimal strings and the client reads BigInt.
import assert from 'node:assert/strict'
import { Accounts, OverdrawnError as ClientOverdrawnError } from './errorBigintClient.gen'
import { serveAccountsRpc, AccountsServer, OverdrawnError } from './errorBigintServer.gen'

const big = 2n ** 64n + 1n

const overdrawn = () => new OverdrawnError({ total: big, ledgerId: -big, details: { shortfall: big, history: [1n, big] } })

const service: AccountsServer<null> = {
  async debit() {
    throw overdrawn()
  },
  async follow(_ctx, _req, stream) {
    await stream.write({ n: 1 })
    throw overdrawn()
  },
}

const serve = async (input: RequestInfo | URL, init?: RequestInit) =>
  (await serveAccountsRpc(service, null, new Request(input as string, init))) ?? new Response(null, { status: 404 })

const checkError = (err: unknown) => {
  assert.ok(err instanceof ClientOverdrawnError)
  assert.equal(err.total, big)
  assert.equal(err.ledgerId, -big)
  assert.deepEqual(err.details, { shortfall: big, history: [1n, big] })
}

const unary = async () => {
  const res = await serve('http://localhost/rpc/Accounts/Debit', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"amount":1}' })
  assert.equal(res.status, 402)
  assert.deepEqual(await res.json(), {
    error: 'Overdrawn', code: 1001, msg: 'Overdrawn', status: 402,
    total: String(big), ledgerId: String(-big),
    details: { shortfall: String(big), history: ['1', String(big)] },
  })

  await assert.rejects(new Accounts('http://localhost', serve).debit({ amount: 1 }), (err) => (checkError(err), true))
}

const stream = async () => {
  const errors: unknown[] = []
  await new Accounts('http://localhost', serve).follow({ count: 1 }, { onMessage: () => {}, onError: (err) => errors.push(err) }).closed
  assert.equal(errors.length, 1)
  checkError(errors[0])
}

const main = async () => {
  await unary()
  await stream()
  console.log('error-bigint: OK')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
