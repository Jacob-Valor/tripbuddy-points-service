import { useQuery } from "@tanstack/react-query";
import { points, unwrap } from "../../lib/api/points-client";

type Me = { subject?: string; permissions?: string[]; expires_at?: string };

// What the server says this token may do (spec §12): the screen shows the server's view, not
// the claims the browser decoded.
export function useMe() {
  return useQuery({ queryKey: ["me"], queryFn: () => unwrap<Me>(points.GET("/api/v1/admin/me")) });
}

export function groupPermissions(perms: readonly string[]): { prefix: string; items: string[] }[] {
  const groups = new Map<string, Set<string>>();
  for (const p of perms) {
    const prefix = p.split(".")[0] ?? p;
    groups.set(prefix, (groups.get(prefix) ?? new Set()).add(p));
  }
  return [...groups.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([prefix, items]) => ({ prefix, items: [...items].sort() }));
}

export function minutesLeft(expiresAt: string, now: number): number {
  return Math.max(0, Math.ceil((Date.parse(expiresAt) - now) / 60_000));
}
