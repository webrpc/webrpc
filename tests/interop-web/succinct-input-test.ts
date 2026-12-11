// Hand-written JSON schemas can use a scalar or list as the whole RPC request.
import assert from 'node:assert/strict'
import { Inputs, serveInputsRpc, type InputsServer } from './succinctInput.gen'
// @ts-expect-error the generated ES module has no declaration file
import { Inputs as JsInputs, serveInputsRpc as serveJs } from './succinctInput.gen.mjs'

const integer: InputsServer['integer'] = async (_ctx, value) => {
  assert.equal(value, 9007199254740993n)
  return { values: [value.toString()] }
}
const service: InputsServer = {
  integer,
  aliasedInteger: integer,
  async flag(_ctx, value) {
    assert.equal(value, false)
    return { values: [] }
  },
  async count(_ctx, value) {
    assert.equal(value, 0)
    return { values: [] }
  },
  async text(_ctx, value) { return { values: [value] } },
  async list(_ctx, values) { return { values } },
  async object(_ctx, reply) { return reply },
  async ping() { return {} },
}

async function check(Client: typeof Inputs, serve: typeof serveInputsRpc) {
  const base = 'http://localhost'
  const fetchLocal: typeof fetch = async (url, init) => {
    const res = await serve(service, null, new Request(url, init))
    assert.ok(res)
    return res
  }
  const api = new Client(base, fetchLocal)
  assert.deepEqual(await api.flag(false), { values: [] })
  assert.deepEqual(await api.count(0), { values: [] })
  for (const name of ['Integer', 'AliasedInteger']) {
    const post = (value: unknown) => fetchLocal(base + '/rpc/Inputs/' + name, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value),
    })
    const ok = await post('9007199254740993')
    assert.equal(ok.status, 200, name)
    assert.deepEqual(await ok.json(), { values: ['9007199254740993'] })
    for (const invalid of [42, null, '1.5']) {
      const bad = await post(invalid)
      assert.equal(bad.status, 400, name)
      assert.equal((await bad.json()).error, 'WebrpcBadRequest')
    }
  }
  for (const value of ['x', '', 'null']) {
    assert.deepEqual(await api.text(value), { values: [value] })
  }
  assert.deepEqual(await api.list(['a', 'b']), { values: ['a', 'b'] })
  assert.deepEqual(await api.object({ values: ['a'] }), { values: ['a'] })
  for (const name of ['Object', 'Ping']) {
    for (const value of [false, 'x', []]) {
      const bad = await fetchLocal(base + '/rpc/Inputs/' + name, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value),
      })
      assert.equal(bad.status, 400)
      assert.equal((await bad.json()).cause, 'request data must be a JSON object')
    }
  }
}

async function main() {
  await check(Inputs, serveInputsRpc)
  await check(JsInputs, serveJs)
}

main().catch(error => { console.error(error); process.exitCode = 1 })
