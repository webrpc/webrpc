// This project checks the documented opt-in without changing the default-error tests.
import { useMutation, useQuery } from '@tanstack/react-query'
import { expectTypeOf } from 'vitest'
import type { Catalog, WebrpcError } from '../service.gen'

declare module '@tanstack/react-query' {
  interface Register {
    defaultError: WebrpcError
  }
}

export function useRegisteredErrors(api: Catalog) {
  expectTypeOf(useQuery(api.queryOptions.count()).error).toEqualTypeOf<WebrpcError | null>()
  expectTypeOf(useMutation(api.mutationOptions.save()).error).toEqualTypeOf<WebrpcError | null>()
}
