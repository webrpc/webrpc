import { Todos } from './client.gen'

export const api = new Todos(window.location.origin, fetch)
