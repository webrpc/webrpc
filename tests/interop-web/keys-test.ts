import assert from 'node:assert/strict'
import { Keys as TsClient, Other as TsOther, serveKeysRpc as serveTs, type KeysServer } from './keys.gen'
// @ts-expect-error generated JS module has no declaration file
import { Keys as JsClient, Other as JsOther, serveKeysRpc as serveJs } from './keys.gen.mjs'

// Decoding a struct keeps only its declared fields, as Go's decoder does, on the
// server and the client alike. Map and any values keep all their keys. Raw JSON
// keeps an own __proto__ key, as JSON.parse makes one.
const doc = `{
  "item": { "id": 1, "secret": "s", "rogue": 1, "__proto__": { "polluted": true } },
  "items": [{ "id": 2, "rogue": 1 }],
  "byName": { "a": { "id": 3, "rogue": 1 }, "__proto__": { "id": 4, "rogue": 1 } },
  "meta": { "k": { "deep": 1 }, "__proto__": { "x": 1 } },
  "extra": { "free": 1, "__proto__": { "y": 1 } },
  "note": null,
  "rogue": 1,
  "__proto__": { "polluted": true }
}`
// A field with "+ json = -" (secret) has no wire name: its key is undeclared too.
const kept = '{"item":{"id":1},"items":[{"id":2}],"byName":{"a":{"id":3},"__proto__":{"id":4}},' +
  '"meta":{"k":{"deep":1},"__proto__":{"x":1}},"extra":{"free":1,"__proto__":{"y":1}}'
// A server drops a null optional field; a client keeps the response as sent.
const serverDoc = kept + '}'
const clientDoc = kept + ',"note":null}'

const checkDoc = (label: string, value: any, want: string) => {
  assert.equal(JSON.stringify(value), want, label)
  for (const struct of [value, value.item, value.items[0], value.byName.a]) {
    assert.equal(Object.getPrototypeOf(struct), Object.prototype, `${label}: a struct keeps Object.prototype`)
  }
  assert.ok(Object.hasOwn(value.byName, '__proto__'), `${label}: a map keeps its __proto__ key`)
  assert.equal(Object.getPrototypeOf(value.byName), Object.prototype, `${label}: as an own key`)
  assert.equal(({} as any).polluted, undefined, `${label}: no prototype pollution`)
}

const servers = async () => {
  for (const [label, serve] of [['TypeScript server', serveTs], ['JavaScript server', serveJs]] as const) {
    const seen: { [method: string]: any } = {}
    const service: KeysServer<null> = {
      async echo(_ctx, req) { seen.echo = req; return req },
      async find(_ctx, req) { seen.find = req; return req },
      async put(_ctx, req) { seen.put = req; return { doc: req.doc } },
      async touch() { return {} },
      async lookup() { return { doc: JSON.parse(serverDoc) } },
    }
    const call = async (method: string, path: string, body: string) => {
      const res = await serve(service, null, new Request('http://localhost' + path, {
        method, headers: { 'Content-Type': 'application/json' }, body,
      }))
      assert.equal(res?.status, 200, `${label}: ${path}: ${await res?.clone().text()}`)
    }
    await call('POST', '/rpc/Keys/Echo', `{ "doc": ${doc}, "rogue": 1 }`)
    assert.deepEqual(Object.keys(seen.echo), ['doc'], `${label}: named arguments`)
    checkDoc(`${label}: Echo`, seen.echo.doc, serverDoc)
    await call('POST', '/rpc/Keys/Find', doc)
    checkDoc(`${label}: succinct Find`, seen.find, serverDoc)
    // A REST route's body fields, next to a path param.
    await call('PUT', '/rpc/docs/7', `{ "doc": ${doc}, "rogue": 1 }`)
    assert.deepEqual(Object.keys(seen.put), ['id', 'doc'], `${label}: REST body fields`)
    assert.equal(seen.put.id, 7)
    checkDoc(`${label}: REST Put`, seen.put.doc, serverDoc)
  }
}

const clients = async () => {
  for (const [label, Client, Other] of [['TypeScript client', TsClient, TsOther], ['JavaScript client', JsClient, JsOther]] as const) {
    const stub = async () => new Response(body, { status: 200 })
    let body = ''
    const respond = (text: string) => { body = text; return new Client('http://localhost', stub) }
    const echoed = await respond(`{ "doc": ${doc}, "rogue": 1 }`).echo({ doc: JSON.parse(serverDoc) })
    assert.deepEqual(Object.keys(echoed), ['doc'], `${label}: named outputs`)
    checkDoc(`${label}: Echo`, echoed.doc, clientDoc)
    checkDoc(`${label}: succinct Find`, await respond(doc).find(JSON.parse(serverDoc)), clientDoc)
    const put = await respond(`{ "doc": ${doc}, "rogue": 1 }`).put({ id: 7, doc: JSON.parse(serverDoc) })
    checkDoc(`${label}: REST Put`, put.doc, clientDoc)

    // Keys.Echo and Other.Echo share the EchoResponse type, but Keys.Echo has no label.
    const labelled = `{ "doc": ${serverDoc}, "label": "other" }`
    body = labelled
    assert.deepEqual(Object.keys(await new Other('http://localhost', stub).echo({ doc: JSON.parse(serverDoc) })), ['doc', 'label'], `${label}: Other.Echo`)
    assert.deepEqual(Object.keys(await respond(labelled).echo({ doc: JSON.parse(serverDoc) })), ['doc'], `${label}: Keys.Echo decodes its own outputs`)
    // A method with no outputs resolves with {}, not the body.
    assert.deepEqual(await respond('{ "rogue": 1 }').touch({ doc: JSON.parse(serverDoc) }), {}, `${label}: no outputs`)

    // queryOptions sends a JSON copy of req, the URL and body of a direct call: a
    // toJSON method applies. Its key is the one queryKey gives for req.
    class Tagged { own = 'not sent'; toJSON() { return { tag: 1 } } }
    class Name { own = 'not sent'; toJSON() { return 'tagged' } }
    const sent: string[] = []
    const capture = new Client('http://localhost', async (url: string, init?: RequestInit) => {
      sent.push(`${init?.method} ${url} ${init?.body ?? ''}`)
      return new Response(`{ "doc": ${serverDoc} }`, { status: 200 })
    })
    const echoReq = { doc: { ...JSON.parse(serverDoc), extra: new Tagged() } }
    const lookupReq = { id: 7, name: new Name() as unknown as string }
    const signal = new AbortController().signal
    for (const [name, direct, options, key] of [
      ['Echo', () => capture.echo(echoReq), capture.queryOptions.echo(echoReq), capture.queryKey.echo(echoReq)],
      ['Lookup', () => capture.lookup(lookupReq), capture.queryOptions.lookup(lookupReq), capture.queryKey.lookup(lookupReq)],
    ] as const) {
      sent.length = 0
      await direct()
      await options.queryFn({ signal })
      assert.match(sent[0]!, /tag/, `${label}: ${name} sends toJSON`)
      assert.equal(sent[1], sent[0], `${label}: queryOptions.${name} sends what a direct call sends`)
      assert.equal(JSON.stringify(options.queryKey), JSON.stringify(key), `${label}: queryOptions.${name} has queryKey's key`)
    }
  }
}

// Keys.echo() is typed with its own outputs: Other.Echo's required label, which
// the decoder drops, is not part of it. tsc checks this.
type KeysEcho = Awaited<ReturnType<TsClient['echo']>>
const keysEchoHasNoLabel: 'label' extends keyof KeysEcho ? false : true = true
assert.ok(keysEchoHasNoLabel)

const main = async () => {
  await servers()
  await clients()
  console.log('All undeclared-key tests passed.')
}

main().catch((error) => { console.error(error); process.exitCode = 1 })
