// Switches whose normal state is off: off means a feature is not turned on yet, not that staff
// stopped something. The funder accounts shadow (intent 0028) starts off and stays off until it is
// switched on in staging; sponsor campaign earns (intent 0037) and creator cash earning and the
// Founding guarantee (intent 0042, migration 00030) start off until the Legal check; review earning
// (intent 0050) and the daily streak (intent 0051) start off until the product owner accepts them.
// None may raise the "switches off" count on every screen.
const OFF_BY_DEFAULT: Readonly<Record<string, true>> = {
  "ledger.funder_shadow": true,
  "earn.rule.sponsor_activity": true,
  "creator.earn": true,
  "creator.guarantee": true,
  "earn.rule.review": true,
  "earn.rule.streak": true,
};

export const isOffIncident = (s: { key: string; off: boolean }) => s.off && OFF_BY_DEFAULT[s.key] !== true;
