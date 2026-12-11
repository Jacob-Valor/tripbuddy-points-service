// The Founding Creator cap, "max 10 creators" (BuddyPoint_HowItWorks_draft_16.md:150). No setting
// carries it: identity enforces it on invites (intent 0044, "Delivered by other teams"); the page
// only shows the count against it.
export const FOUNDING_CAP = 10;

// Identity's invite page from /config.json (IDENTITY_INVITE_URL), or null while identity has none:
// Invite is then shown disabled, never as a dead link.
export function inviteHref(url: string | undefined): string | null {
  return url ? url : null;
}
