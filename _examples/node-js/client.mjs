import { fileURLToPath } from 'node:url'
import { Example } from './client.gen.mjs'

export const run = async (url) => {
  const api = new Example(url, fetch)
  const { user } = await api.getUser({ userId: 1 })
  console.log('getUser(1):', user)
  try {
    await api.getUser({ userId: 2 })
    throw new Error('expected a UserNotFound error')
  } catch (err) {
    // A generated error class, such as UserNotFoundError, with name, code, message, status and cause.
    console.log('getUser(2):', err.name, err.code, err.cause)
    return { user, err }
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await run('http://localhost:4242')
}
