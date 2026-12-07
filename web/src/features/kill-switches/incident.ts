// Switches whose normal state is off: off means a feature is not turned on yet, not that staff
// stopped something. The funder accounts shadow (intent 0028) starts off and stays off until it is
// switched on in staging, so it must not raise the "switches off" count on every screen.
const OFF_BY_DEFAULT: Readonly<Record<string, true>> = { "ledger.funder_shadow": true };

export const isOffIncident = (s: { key: string; off: boolean }) => s.off && OFF_BY_DEFAULT[s.key] !== true;
