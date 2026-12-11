// A webrpc server in plain JavaScript: the generated serveExampleRpc takes a
// web-standard Request and returns a Response, so it runs on node:http here,
// and the same way on express, Bun or Deno. No dependencies.
import http from 'node:http'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { fileURLToPath } from 'node:url'
import { serveExampleRpc, UserNotFoundError } from './server.gen.mjs'

const users = new Map([[1, { id: 1, username: 'alice' }]])

// Each method takes the context you pass to serveExampleRpc, then the request.
const service = {
  async ping(_ctx) {
    return {}
  },
  async getUser(_ctx, { userId }) {
    const user = users.get(userId)
    if (!user) {
      throw new UserNotFoundError({ cause: `no user ${userId}` })
    }
    return { user }
  },
}

// A client that disconnects mid-response rejects the response pipeline with a
// premature close or a socket error: nothing to report. A failing body stream
// destroys the response too, but with its own error, which is logged.
const disconnectCodes = new Set(['ERR_STREAM_PREMATURE_CLOSE', 'ECONNRESET', 'EPIPE'])

// Write a web-standard Response to a node:http ServerResponse.
export const writeResponse = async (res, response) => {
  res.writeHead(response.status, Object.fromEntries(response.headers))
  if (!response.body) {
    res.end()
    return
  }
  if (res.destroyed || res.closed) {
    // The client is gone already: release the body, such as an open file.
    await response.body.cancel().catch(() => {})
    return
  }
  // Streams the body, such as a file download, without buffering it.
  await pipeline(Readable.fromWeb(response.body), res).catch((err) => {
    if (!disconnectCodes.has(err?.code)) console.error(err)
  })
}

// The Request constructor throws on these methods.
const forbiddenMethods = new Set(['CONNECT', 'TRACE', 'TRACK'])

export const server = http.createServer(async (req, res) => {
  try {
    if (forbiddenMethods.has(req.method)) {
      res.writeHead(405, { Allow: 'POST' }).end()
      return
    }
    let request
    try {
      // Node hands every request a stream; only one with Content-Length or
      // Transfer-Encoding has a body (RFC 9112).
      const hasBody = req.method !== 'GET' && req.method !== 'HEAD' &&
        (req.headers['content-length'] !== undefined || req.headers['transfer-encoding'] !== undefined)
      request = new Request(`http://${req.headers.host}${req.url}`, {
        method: req.method,
        headers: req.headers,
        body: hasBody ? Readable.toWeb(req) : undefined,
        duplex: 'half',
      })
    } catch {
      res.writeHead(400).end()
      return
    }

    const response = await serveExampleRpc(service, {}, request)
    if (response === null) {
      res.writeHead(404).end()
      return
    }
    await writeResponse(res, response)
  } catch (err) {
    console.error(err)
    if (!res.headersSent) res.writeHead(500)
    res.end()
  }
})

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  server.listen(4242, () => console.log('listening on http://localhost:4242'))
}
