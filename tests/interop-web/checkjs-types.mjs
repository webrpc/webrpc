// Type-only checks of the generated JavaScript client under checkJs
// (tsconfig.checkjs.json); never run.
import { Stream } from './streamClient.gen.mjs'

const client = new Stream('http://localhost')

/** @type {readonly ['Stream', 'watch']} */
export const prefix = client.queryKey.watch()

/** @type {readonly ['Stream', 'watch', import('./streamClient.gen.mjs').WatchRequest]} */
export const key = client.queryKey.watch({ key: 'k', count: 1 })

// @ts-expect-error a prefix is not the key of one query
/** @type {readonly ['Stream', 'watch', unknown]} */ export const notKey = client.queryKey.watch()

// @ts-expect-error the request must match the method's input
export const badKey = client.queryKey.watch({ key: 1 })
