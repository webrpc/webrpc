import assert from 'node:assert/strict'
import * as api from './tsNames.gen'

const service: api.BigIntServer = {
  async echo(_ctx, req) {
    assert.equal(typeof req.amount, 'bigint')
    return req
  },
  async probe(_ctx, req) { return req },
  async upload(_ctx, req) { return { size: req.data.size } },
  async read(_ctx, req) { return { value: req.value } },
  async fail() { throw new api.OddError() },
}

async function main() {
  const version: api.VersionFromHeader = { header: api.WebrpcHeader }
  assert.equal(version.header, 'Webrpc')
  assert.equal(api.VersionFromHeader(new Headers()).schemaName, '')
  const url = 'http://localhost'
  const client = new api.BigInt(url, async (input, init) => {
    const res = await api.serveBigIntRpc(service, null, new Request(input, init))
    assert.ok(res)
    return res
  })
  const req: api.Response = { values: [api.Object.Label], amount: 9007199254740993n }
  assert.equal(req.values[0], "it's a label")
  assert.deepEqual(await client.echo(req), req)
  assert.deepEqual(await client.read({ value: "test" }), { value: "test" })
  assert.deepEqual(await client.probe({ n: 16777217 }), { n: 16777216 })
  assert.deepEqual(await client.upload({ data: new File(['abc'], 'a.txt') }), { size: 3 })
  await assert.rejects(client.fail(), (err) =>
    err instanceof api.OddError && err.message === "it's a `tick` and ${x}")
  const offline = new api.BigInt(url, () => Promise.reject('offline'))
  await assert.rejects(offline.fail(), (err) =>
    err instanceof api.WebrpcRequestFailedError && err.cause === 'fetch(): offline')
}
main().catch((err) => { console.error(err); process.exitCode = 1 })
