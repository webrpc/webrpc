// Starts the server on a free port, runs the client against it and checks the result.
import assert from 'node:assert/strict'
import { once } from 'node:events'
import { run } from './client.mjs'
import { server } from './server.mjs'

server.listen(0, '127.0.0.1')
await once(server, 'listening')
try {
  const { user, err } = await run(`http://127.0.0.1:${server.address().port}`)
  assert.deepEqual(user.toJSON(), { id: 1, username: 'alice' })
  assert.equal(err.code, 1000)
  assert.equal(err.status, 404)

  // A method the Request constructor rejects gets a 405 from the adapter.
  const { request } = await import('node:http')
  const trace = await new Promise((resolve, reject) => {
    request({ host: '127.0.0.1', port: server.address().port, method: 'TRACE', path: '/rpc/Example/Ping' }, resolve).on('error', reject).end()
  })
  assert.equal(trace.statusCode, 405)
  assert.equal(trace.headers.allow, 'POST')
  trace.resume()
  console.log('ok')
} finally {
  server.close()
}
