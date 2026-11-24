import { useQuery } from "@tanstack/react-query";
import { ApiError } from "../../lib/api/errors";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type ReportRun = components["schemas"]["ReportRun"];

export function useReports() {
  return useQuery({ queryKey: ["reports"], queryFn: () => unwrap<ReportRun[]>(points.GET("/api/v1/admin/reports")) });
}

// download saves the stored CSV byte for byte and checks it against the server's sha256.
export async function downloadReport(month: string): Promise<void> {
  const { data, response } = await points.GET("/api/v1/admin/reports/{month}.csv", {
    params: { path: { month } },
    parseAs: "blob",
  });
  if (!response.ok || !data) throw new ApiError(response.status, `HTTP_${response.status}`, response.statusText);
  const blob = data as Blob;
  const want = response.headers.get("X-Content-SHA256") ?? "";
  const got = [...new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer()))]
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
  if (want !== got) throw new ApiError(0, "CHECKSUM_MISMATCH", `sha256 ${got} does not match ${want}`);
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = `buddy-points-outstanding-${month}.csv`;
  a.click();
  URL.revokeObjectURL(a.href);
}
