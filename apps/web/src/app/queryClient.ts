import { QueryClient } from '@tanstack/react-query'
import { ApiError } from '@/api/client'

/** 4xx 응답은 다시 시도해도 같으므로 재시도하지 않는다. 네트워크·5xx만 두 번 다시 시도한다 */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        refetchOnWindowFocus: false,
        retry: (count, err) =>
          !(err instanceof ApiError && err.status >= 400 && err.status < 500) && count < 2,
      },
      mutations: { retry: false },
    },
  })
}
