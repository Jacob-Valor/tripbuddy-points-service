// When a sign-in buddy blinks: only as an idle loop ends (both animations start from the same
// pose, so the swap shows no jump), every second loop, and never under Reduce Motion or while
// the page is hidden.
export function nextBlink({ loops, reduce, visible }: { loops: number; reduce: boolean; visible: boolean }): boolean {
  return !reduce && visible && loops > 0 && loops % 2 === 1;
}
