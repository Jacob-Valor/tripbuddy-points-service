import { Link } from "@tanstack/react-router";

const linkClass = "mono inline-flex min-h-6 items-center whitespace-nowrap text-ink-2 hover:text-ink hover:underline";

export function VoucherLink({ id }: { id: number }) {
  return (
    <Link to="/vouchers/$voucherId" params={{ voucherId: String(id) }} className={linkClass}>
      #{id}
    </Link>
  );
}

export function VendorLink({ id }: { id: string }) {
  return (
    <Link to="/vendors/$vendorId/staff" params={{ vendorId: id }} className={linkClass}>
      {id}
    </Link>
  );
}

export function UserLink({ id }: { id: string }) {
  return (
    <Link to="/wallets/$userId" params={{ userId: id }} className={linkClass}>
      {id}
    </Link>
  );
}
