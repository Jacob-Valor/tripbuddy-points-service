// The bridge between the points client (plain module code) and the authenticator-code prompt (a
// React dialog): the client asks, the dialog answers true once identity accepted the code and the
// session holds a token that carries it, false when the staff member cancelled. Calls refused at
// the same moment (MFA_REQUIRED on every query of a page) share one prompt.
type Prompt = () => Promise<boolean>;

let prompt: Prompt | null = null;
let pending: Promise<boolean> | null = null;

export function setReauthPrompt(p: Prompt | null): void {
  prompt = p;
}

export function reauthenticate(): Promise<boolean> {
  if (!prompt) return Promise.resolve(false);
  pending ??= prompt().finally(() => {
    pending = null;
  });
  return pending;
}
