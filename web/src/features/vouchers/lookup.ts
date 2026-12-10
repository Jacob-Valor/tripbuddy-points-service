// What staff typed in the voucher lookup: a backup code (read the vendor's way: case, spaces, "-"
// and O/I/L forgiven, as the server's NormalizeCode) or a voucher id ("#123" or digits). Ten
// Crockford symbols are a code even when they are all digits; "#" forces an id.
export const CODE_LEN = 10;
const CROCKFORD = /^[0-9A-HJKMNP-TV-Z]+$/;

export function normalizeCode(s: string): string {
  return s.toUpperCase().replace(/[\s-]/g, "").replace(/O/g, "0").replace(/[IL]/g, "1");
}

export type Lookup = { kind: "id"; id: string } | { kind: "code"; code: string };

export function parseLookup(input: string): Lookup | null {
  const s = input.trim();
  if (/^#\d{1,18}$/.test(s)) return idOf(s.slice(1));
  const code = normalizeCode(s);
  if (code.length === CODE_LEN && CROCKFORD.test(code)) return { kind: "code", code };
  if (/^\d{1,18}$/.test(s)) return idOf(s);
  return null;
}

function idOf(digits: string): Lookup | null {
  const id = digits.replace(/^0+/, "");
  return id ? { kind: "id", id } : null;
}
