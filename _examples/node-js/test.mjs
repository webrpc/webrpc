// Starts the server on a free port, runs the client against it and checks the result.
import assert from 'node:assert/strict'
import { once } from 'node:events'
import http from 'node:http'
import { connect } from 'node:net'
import { run } from './client.mjs'
import { server, writeResponse } from './server.mjs'

server.listen(0, '127.0.0.1')
await once(server, 'listening')
try {
  const { user, err } = await run(`http://127.0.0.1:${server.address().port}`)
  assert.deepEqual(user, { id: 1, username: 'alice' })
  assert.equal(err.name, 'UserNotFound')
  assert.equal(err.code, 1000)
  assert.equal(err.status, 404)

  // A method the Request constructor rejects gets a 405 from the adapter.
  const trace = await new Promise((resolve, reject) => {
    http.request({ host: '127.0.0.1', port: server.address().port, method: 'TRACE', path: '/rpc/Example/Ping' }, resolve).on('error', reject).end()
  })
  assert.equal(trace.statusCode, 405)
  assert.equal(trace.headers.allow, 'POST')
  trace.resume()

  // A POST without Content-Length or Transfer-Encoding has no body: {}.
  const raw = await new Promise((resolve, reject) => {
    const socket = connect(server.address().port, '127.0.0.1', () => {
      socket.write('POST /rpc/Example/Ping HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n')
    })
    let data = ''
    socket.on('data', (chunk) => (data += chunk)).on('end', () => resolve(data)).on('error', reject)
  })
  assert.match(raw, /^HTTP\/1\.1 200 /, 'bodyless POST')

  // Pipeline error handling in writeResponse:
  // - upstream body error with ERR_STREAM_UNABLE_TO_PIPE must be logged;
  // - real client disconnects (before or during streaming) stay silent.
  const logged = []
  const origError = console.error
  console.error = (...args) => logged.push(args)
  let bodyCancelled = false
  let doneUpstream, doneDisconnect, doneClosedBefore
  const streamServer = http.createServer(async (req, res) => {
    if (req.url === '/upstream-err') {
      const body = new ReadableStream({
        start(ctrl) {
          ctrl.enqueue(new TextEncoder().encode('chunk'))
          const err = new Error('upstream pipe failed')
          err.code = 'ERR_STREAM_UNABLE_TO_PIPE'
          ctrl.error(err)
        },
      })
      await writeResponse(res, new Response(body))
      doneUpstream()
    } else if (req.url === '/disconnect') {
      const body = new ReadableStream({
        pull(ctrl) {
          ctrl.enqueue(Buffer.alloc(64 * 1024, 65))
        },
      })
      await writeResponse(res, new Response(body))
      doneDisconnect()
    } else if (req.url === '/closed-before') {
      if (!res.closed) await once(res, 'close')
      const body = new ReadableStream({
        start(ctrl) {
          ctrl.enqueue(new TextEncoder().encode('chunk'))
        },
        cancel() {
          bodyCancelled = true
        },
      })
      await writeResponse(res, new Response(body))
      doneClosedBefore()
    }
  })
  streamServer.listen(0, '127.0.0.1')
  await once(streamServer, 'listening')
  try {
    const port = streamServer.address().port

    // 1. Upstream ERR_STREAM_UNABLE_TO_PIPE is logged.
    const upstreamDone = new Promise((r) => (doneUpstream = r))
    await new Promise((resolve) => {
      const req = http.get({ host: '127.0.0.1', port, path: '/upstream-err' }, (res) => {
        res.on('data', () => {})
        res.on('error', resolve)
        res.on('close', resolve)
      })
      req.on('error', resolve)
    })
    await upstreamDone
    assert.equal(logged.length, 1, 'upstream ERR_STREAM_UNABLE_TO_PIPE should be logged')
    assert.equal(logged[0][0]?.code, 'ERR_STREAM_UNABLE_TO_PIPE')

    // 2. Real client disconnect mid-stream is silent.
    logged.length = 0
    const disconnectDone = new Promise((r) => (doneDisconnect = r))
    const sock1 = connect(port, '127.0.0.1', () => {
      sock1.write('GET /disconnect HTTP/1.1\r\nHost: localhost\r\n\r\n')
    })
    sock1.once('data', () => sock1.resetAndDestroy())
    await disconnectDone
    assert.equal(logged.length, 0, 'client disconnect mid-stream should not be logged')

    // 3. Client disconnect before writeResponse cancels the body and is silent.
    logged.length = 0
    const closedBeforeDone = new Promise((r) => (doneClosedBefore = r))
    const sock2 = connect(port, '127.0.0.1', () => {
      sock2.write('GET /closed-before HTTP/1.1\r\nHost: localhost\r\n\r\n')
      sock2.destroy()
    })
    await closedBeforeDone
    assert.equal(bodyCancelled, true, 'body should be cancelled when client already disconnected')
    assert.equal(logged.length, 0, 'client disconnect before writeResponse should not be logged')
  } finally {
    console.error = origError
    streamServer.close()
  }

  console.log('ok')
} finally {
  server.close()
}
