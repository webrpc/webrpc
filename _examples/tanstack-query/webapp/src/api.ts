import { Todos, type WebrpcError } from './client.gen'

export const api = new Todos(window.location.origin, fetch)

// Every error of the generated client is a WebrpcError, so register it as
// TanStack Query's error type: query.error and mutation.error are then typed.
declare module '@tanstack/react-query' {
  interface Register {
    defaultError: WebrpcError
  }
}
