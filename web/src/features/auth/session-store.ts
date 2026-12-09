import type { Session } from "./session";

// A writer for one renewal or step-up, bound to the generation it started in: once a sign-in or
// sign-out has opened a newer one, save and end do nothing.
export type SessionWriter = { live: () => boolean; save: (s: Session) => void; end: () => void };

// One tab's session. replace (sign-in, sign-out) opens a new generation; save does not. So an
// identity answer that comes back after a sign-out, and maybe someone else's sign-in in the same
// tab, can neither put the old person back nor sign the new one out.
export function createSessionStore(initial: Session | null, persist: (s: Session | null) => void) {
  let session = initial;
  let generation = 0;
  const write = (s: Session | null) => {
    session = s;
    persist(s);
  };
  const replace = (s: Session | null) => {
    generation++;
    write(s);
  };
  return {
    current: () => session,
    replace,
    writer(): SessionWriter {
      const at = generation;
      const live = () => at === generation;
      return {
        live,
        save: (s) => {
          if (live()) write(s);
        },
        end: () => {
          if (live()) replace(null);
        },
      };
    },
  };
}
