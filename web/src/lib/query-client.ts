import { QueryClient } from "@tanstack/react-query";
import { ApiError } from "./api/errors";

// Retries only for network and busy errors; a 4xx answer is final. No optimistic updates on money.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 15_000,
      retry: (count, err) => count < 2 && (!(err instanceof ApiError) || err.status >= 500),
    },
    mutations: { retry: false },
  },
});
