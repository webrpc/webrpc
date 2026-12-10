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
  console.log('ok')
} finally {
  server.close()
}
