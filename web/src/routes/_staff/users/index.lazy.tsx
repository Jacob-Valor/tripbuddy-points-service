import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { Card } from "../../../components/ui/card";
import { UserSearch } from "../../../features/users/components/UserSearch";
import { useUserStatusI18n } from "../../../features/users/i18n";

export const Route = createLazyFileRoute("/_staff/users/")({ component: Users });

function Users() {
  const { t } = useUserStatusI18n();
  return (
    <>
      <PageHeader title={t("nav.userStatus")} subtitle={t("userStatus.help")} />
      <Card className="max-w-2xl">
        <UserSearch />
      </Card>
    </>
  );
}
