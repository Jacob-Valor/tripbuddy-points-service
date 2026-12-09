import { useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";
import { useState } from "react";
import { Button } from "../../../components/ui/button";
import { Input, Label } from "../../../components/ui/input";
import { useUserStatusI18n } from "../i18n";

export function UserSearch({ initial = "" }: { initial?: string }) {
  const { t } = useUserStatusI18n();
  const navigate = useNavigate();
  const [userId, setUserId] = useState(initial);
  return (
    <form
      className="flex flex-wrap items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (userId.trim()) navigate({ to: "/users/$userId", params: { userId: userId.trim() } });
      }}
    >
      <Label className="min-w-0 flex-1 basis-60">
        {t("userStatus.userId")}
        <Input
          className="mono"
          placeholder="u_…"
          autoComplete="off"
          spellCheck={false}
          value={userId}
          onChange={(e) => setUserId(e.target.value)}
        />
      </Label>
      <Button type="submit" variant="primary" size="lg" className="max-[600px]:w-full">
        <Search aria-hidden />
        {t("userStatus.show")}
      </Button>
    </form>
  );
}
