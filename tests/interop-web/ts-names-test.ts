import assert from 'node:assert/strict'
import * as api from './tsNames.gen'
import { Uploads } from './uploadNames.gen'

const service: api.BigIntServer = {
  async echo(_ctx, req) {
    assert.equal(typeof req.amount, 'bigint')
    return req
  },
  async probe(_ctx, req) { return req },
  async upload(_ctx, req) { return { size: req.data.size } },
  async read(_ctx, req) { return { value: req.value } },
  async fail() { throw new api.OddError() },
  async watch(_ctx, _req, stream) { await stream.write({ value: 'hello' }) },
}

async function checkUploadProperties() {
  const client = new Uploads('http://localhost', async (input, init) => {
    const request = new Request(input, init)
    const form = await request.formData()
    const parts = [...form.entries()]
    assert.deepEqual(parts.map(([name]) => name), ['json', 'json', 'attachment'])
    const metadata = form.get('json')
    assert.ok(typeof metadata === 'string')
    const placeholders = { json: null, attachment: null }
    assert.deepEqual(JSON.parse(metadata),
      request.url.endsWith('/Upload') ? { req: placeholders } : placeholders)
    const [, file] = form.getAll('json')
    const extra = form.get('attachment')
    assert.ok(file instanceof File && extra instanceof File)
    assert.deepEqual([await file.text(), await extra.text()], ['main file', 'other file'])
    return Response.json({ size: file.size })
  })
  const doc = { json: new File(['main file'], 'a'), attachment: new File(['other file'], 'b') }
  await client.upload({ req: doc })
  assert.deepEqual(await client.attach(doc), { size: 9 })
}

async function main() {
  await checkUploadProperties()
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
  const messages: string[] = []
  await client.watch({
    onMessage: ({ value }) => messages.push(value),
    onError: (err) => { throw err },
  }).closed
  assert.deepEqual(messages, ['hello'])

  const truncated = new api.BigInt(url, async () => new Response('é'))
  await assert.rejects(truncated.watch({
    onMessage: () => assert.fail('a truncated line cannot produce a message'),
    onError: (err) => { throw err },
  }).closed, (err) => err instanceof api.WebrpcStreamLostError &&
    err.cause === 'reader.read(): stream ended mid-line, after 2 bytes of a line')
  await assert.rejects(client.fail(), (err) =>
    err instanceof api.OddError && err.message === "it's a `tick` and ${x}")
  const offline = new api.BigInt(url, () => Promise.reject('offline'))
  await assert.rejects(offline.fail(), (err) =>
    err instanceof api.WebrpcRequestFailedError && err.cause === 'fetch(): offline')
}
main().catch((err) => { console.error(err); process.exitCode = 1 })
