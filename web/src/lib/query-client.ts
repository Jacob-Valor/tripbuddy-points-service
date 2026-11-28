import { QueryClient } from "@tanstack/react-query";
import { isRefusal } from "./api/errors";

// Retries only for outages (network, busy, 5xx); a refusal is final. No optimistic updates on money.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 15_000,
      retry: (count, err) => count < 2 && !isRefusal(err),
    },
    mutations: { retry: false },
  },
});
