import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useUserStatus } from "../../../features/users/api";
import { UserSearch } from "../../../features/users/components/UserSearch";
import { UserStatusView } from "../../../features/users/components/UserStatusView";
import { useUserStatusI18n } from "../../../features/users/i18n";

export const Route = createLazyFileRoute("/_staff/users/$userId")({ component: User });

// Keyed by user, so the search box starts from the id on screen.
function User() {
  const { userId } = Route.useParams();
  return <UserPage key={userId} userId={userId} />;
}

function UserPage({ userId }: { userId: string }) {
  const { t } = useUserStatusI18n();
  const q = useUserStatus(userId);
  return (
    <>
      <PageHeader title={t("nav.userStatus")} subtitle={<span className="mono">{userId}</span>} />
      <Card className="max-w-2xl">
        <UserSearch initial={userId} />
      </Card>
      <QueryState query={q} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(s) => (s ? <UserStatusView s={s} /> : <Card className="text-sm">{t("userStatus.noUser")}</Card>)}
      </QueryState>
    </>
  );
}
