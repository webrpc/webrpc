// The text of a bad response in an error's cause (#733): the TypeScript and
// JavaScript clients give its first 200 characters and then its length, never
// the whole text. The cut counts code points.
import assert from 'node:assert/strict'
import * as tsClient from './bigintClient.gen'
// @ts-expect-error generated JS client has no declaration file
import * as jsClient from './bigintClient.gen.mjs'

const request = { id: 1n, ids: [], ledger: { balance: 1n, entries: [] } }
const marker = (chars: number) => `\u2026 (${chars} chars)`

const suite = async (name: string, { BigIntApi, LedgerClientTest, WebrpcBadResponseError }: typeof tsClient) => {
  const unary = async (body: string, status = 200) => {
    const client = new BigIntApi('http://localhost', async () => new Response(body, { status }))
    const err = await client.echo(request).then(() => assert.fail(`${name}: no error for ${body.slice(0, 20)}`), (err) => err)
    assert.ok(err instanceof WebrpcBadResponseError, `${name}: ${err}`)
    return err
  }
  const stream = async (body: string) => {
    const client = new LedgerClientTest('http://localhost', async () => new Response(body))
    const errors: tsClient.WebrpcError[] = []
    await client.watch({ onMessage: () => assert.fail(`${name}: unexpected message`), onError: (err) => errors.push(err) }).closed
    assert.equal(errors.length, 1, name)
    assert.ok(errors[0] instanceof WebrpcBadResponseError, `${name}: ${errors[0]}`)
    return errors[0]
  }
  const ends = (err: tsClient.WebrpcError, want: string) =>
    assert.ok(String(err.cause).endsWith(want), `${name}: cause ${JSON.stringify(err.cause)} does not end with ${JSON.stringify(want)}`)

  // A short text is whole, and so is one of exactly 200 characters.
  ends(await unary('not json'), ': response text: not json')
  ends(await unary('x'.repeat(200)), `: response text: ${'x'.repeat(200)}`)
  // 150 characters in 300 UTF-16 units are still under the limit.
  ends(await unary('\u{1F600}'.repeat(150)), `: response text: ${'\u{1F600}'.repeat(150)}`)

  // A long body: 200 characters and the length. Nothing of the rest is in the error.
  const page = `<html>${'x'.repeat(5000)}TAIL`
  let err = await unary(page, 502)
  ends(err, `: response text: <html>${'x'.repeat(194)}${marker(5010)}`)
  assert.equal(err.message, 'bad response')
  assert.equal(err.status, 502)
  assert.ok(String(err.cause).length < 400, `${name}: cause of ${String(err.cause).length} chars`)
  for (const text of [JSON.stringify(err), String(err), String(err.cause), err.stack ?? '']) {
    assert.ok(!text.includes('TAIL') && !text.includes('x'.repeat(201)), `${name}: the whole body is in ${text.slice(0, 80)}`)
  }

  // A surrogate pair at the cut stays whole: it is the 200th character, in
  // UTF-16 units 199 and 200.
  err = await unary(`${'a'.repeat(199)}\u{1F600}${'b'.repeat(100)}`)
  ends(err, `: response text: ${'a'.repeat(199)}\u{1F600}${marker(300)}`)
  // And a pair after the cut is left out whole.
  err = await unary(`${'a'.repeat(200)}\u{1F600}${'b'.repeat(99)}`)
  ends(err, `: response text: ${'a'.repeat(200)}${marker(300)}`)

  // JSON that is no object, as a result and as an error.
  const list = `[${'1,'.repeat(300)}1]`
  assert.equal((await unary(list)).cause, `expected a JSON object: response text: ${list.slice(0, 200)}${marker(list.length)}`)
  assert.equal((await unary(list, 500)).cause, `expected a JSON error object: response text: ${list.slice(0, 200)}${marker(list.length)}`)

  // A bad bigint value, a string or other JSON.
  const result = (id: unknown) => JSON.stringify({ id, ids: [], ledger: { balance: '1', entries: [] } })
  assert.equal((await unary(result('9'.repeat(199) + 'n' + '9'.repeat(100)))).cause, `invalid bigint value: ${'9'.repeat(199)}n${marker(300)}`)
  const numbers = new Array(300).fill(1)
  assert.equal((await unary(result(numbers))).cause, `invalid bigint value: ${JSON.stringify(numbers).slice(0, 200)}${marker(601)}`)
  assert.equal((await unary(result(12))).cause, 'invalid bigint value: 12')
  // A lone surrogate, which only a JSON escape can carry, is a character of its own.
  assert.equal((await unary(result(`${'a'.repeat(199)}\ud83d${'b'.repeat(100)}`))).cause, `invalid bigint value: ${'a'.repeat(199)}\ud83d${marker(300)}`)

  // A stream line.
  const line = `{"id":"1",${'y'.repeat(1000)}TAIL`
  err = await stream(`${line}\n`)
  ends(err, `: stream line: ${line.slice(0, 200)}${marker(line.length)}`)
  assert.ok(!JSON.stringify(err).includes('TAIL'), name)
  ends(await stream('nope\n'), ': stream line: nope')
  err = await stream(`${JSON.stringify({ id: 'z'.repeat(300), ledger: { balance: '1', entries: [] } })}\n`)
  assert.equal(err.cause, `invalid bigint value: ${'z'.repeat(200)}${marker(300)}`)

  console.log(`    ${name}: OK`)
}

const main = async () => {
  await suite('TypeScript client', tsClient)
  await suite('JavaScript client', jsClient)
  console.log('All response excerpt tests passed.')
}

main().catch((err) => {
  console.error(err)
  process.exit(1)
})
