// Compiled by tsc: the JSDoc types of the JavaScript client, read through allowJs.
import { QueryClient } from '@tanstack/query-core'
import { queryOptions, useMutation, useQuery } from '@tanstack/react-query'
import { expectTypeOf } from 'vitest'
import type { Catalog } from './catalog.gen.mjs'

export function useJavaScriptCatalogQueries(api: Catalog, cache: QueryClient) {
  const options = api.queryOptions.lookup({ filter: { ids: [7n] } })
  expectTypeOf(api.queryKey.lookup()).toEqualTypeOf<readonly ['Catalog', 'lookup']>()
  expectTypeOf(api.queryKey.count).toEqualTypeOf<() => readonly ['Catalog', 'count']>()
  const query = useQuery(options)
  expectTypeOf(query.data).toEqualTypeOf<{ id: bigint } | undefined>()
  expectTypeOf(useQuery(api.queryOptions.count()).data).toEqualTypeOf<{ count: number } | undefined>()

  const tagged = queryOptions(options)
  expectTypeOf(cache.getQueryData(tagged.queryKey)).toEqualTypeOf<{ id: bigint } | undefined>()

  const save = useMutation(api.mutationOptions.save())
  expectTypeOf(save.variables).toEqualTypeOf<{ name: string } | undefined>()
  expectTypeOf(save.data).toEqualTypeOf<{ name: string } | undefined>()
  expectTypeOf(useMutation(api.mutationOptions.upload()).variables).toEqualTypeOf<{ data: Blob } | undefined>()
  expectTypeOf(useMutation(api.mutationOptions.download()).data?.contentType).toEqualTypeOf<string | undefined>()

  // An enum is the union of its wire values, so a number isn't one.
  const intents = useQuery(api.queryOptions.intents()).data?.intents
  expectTypeOf(intents).toEqualTypeOf<('Browse' | 'Buy')[] | undefined>()
  // @ts-expect-error An enum value is a string.
  const asNumber: number | undefined = intents?.[0]

  // A file can't be part of a key, so an upload has only the method's prefix.
  expectTypeOf(api.queryKey.upload).toEqualTypeOf<() => readonly ['Catalog', 'upload']>()
  // @ts-expect-error An upload's key takes no request.
  api.queryKey.upload({ data: new Blob() })
  // @ts-expect-error File uploads are mutations only.
  api.queryOptions.upload
  // @ts-expect-error A download returns a single-use body and is not a query.
  api.queryOptions.download
  return asNumber
}
