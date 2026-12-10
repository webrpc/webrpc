// Compiled by tsc. Hooks need framework context only when actually called.
import { QueryClient } from '@tanstack/query-core'
import { queryOptions, useMutation, useQuery } from '@tanstack/react-query'
import { useQuery as useVueQuery } from '@tanstack/vue-query'
import { expectTypeOf } from 'vitest'
import { WebrpcError } from './service.gen'
import type {
  Catalog, Events, LookupResponse, SaveRequest, SaveResponse, UploadRequest,
  WebrpcFile, WebrpcStreamController,
} from './service.gen'

export function useCatalogQueries(api: Catalog, events: Events, cache: QueryClient) {
  const options = api.queryOptions.lookup({ filter: { ids: [7n] } })
  expectTypeOf(api.queryKey.lookup()).toEqualTypeOf<readonly ['Catalog', 'lookup']>()
  const query = useQuery(options)
  expectTypeOf(query.data).toEqualTypeOf<LookupResponse | undefined>()
  // Promises do not encode their thrown errors. TanStack defaults to Error.
  expectTypeOf(query.error).toEqualTypeOf<Error | null>()
  // Narrow the error to read the webrpc fields.
  if (query.error instanceof WebrpcError) expectTypeOf(query.error.code).toEqualTypeOf<number>()
  expectTypeOf(useVueQuery(options).data.value).toEqualTypeOf<LookupResponse | undefined>()

  const tagged = queryOptions(options)
  expectTypeOf(cache.getQueryData(tagged.queryKey)).toEqualTypeOf<LookupResponse | undefined>()

  const save = useMutation(api.mutationOptions.save())
  expectTypeOf(save.variables).toEqualTypeOf<SaveRequest | undefined>()
  expectTypeOf(save.data).toEqualTypeOf<SaveResponse | undefined>()
  expectTypeOf(useMutation(api.mutationOptions.upload()).variables).toEqualTypeOf<UploadRequest | undefined>()
  expectTypeOf(useMutation(api.mutationOptions.download()).data).toEqualTypeOf<WebrpcFile | undefined>()

  // A file can't be part of a key, so an upload has only the method's prefix.
  expectTypeOf(api.queryKey.upload).toEqualTypeOf<() => readonly ['Catalog', 'upload']>()
  // @ts-expect-error An upload's key takes no request.
  api.queryKey.upload({ data: new Blob() })

  // @ts-expect-error File uploads are mutations only.
  api.queryOptions.upload
  // @ts-expect-error A download returns a single-use body and is not a query.
  api.queryOptions.download
  // @ts-expect-error Input streams cannot be queries.
  api.queryOptions.ingest
  // @ts-expect-error Input streams cannot be mutations.
  api.mutationOptions.ingest
  // @ts-expect-error Output streams cannot be queries.
  api.queryOptions.watch
  // @ts-expect-error Output streams cannot be mutations.
  api.mutationOptions.watch

  // On a stream-only service, queryOptions is the actual RPC method.
  expectTypeOf(events.queryOptions).returns.toEqualTypeOf<WebrpcStreamController>()
}
