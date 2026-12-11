import { expect, test } from "bun:test";
import { renderToString } from "react-dom/server";
import type { BanChange } from "../../lib/api/backend-ban";
import { I18nProvider, type Lang, loadDict } from "../../lib/i18n";
import { BanHistory } from "./components/BanPanel";
import { useUserStatusI18n } from "./i18n";

function History({ items }: { items: BanChange[] }) {
  const { t } = useUserStatusI18n();
  return <BanHistory items={items} t={t} />;
}

const render = async (items: BanChange[], lang: Lang = "en") =>
  renderToString(
    <I18nProvider lang={lang} dict={await loadDict(lang)}>
      <History items={items} />
    </I18nProvider>,
  );

const text = (html: string) => html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ");

const staffBan: BanChange = {
  id: "3f2c8a10-7b4e-4c1d-9e2a-5d6f00000031",
  banned: true,
  kind: "timed",
  until: "2027-01-15T17:00:00Z",
  reason: "Abusive messages to a vendor",
  changed_by: "staff-7",
  changed_at: "2026-12-09T03:00:00Z",
  version: 4,
  source: "admin_ban",
};

// Written by PATCH /users/{id}/status before the ban API: no version, reason, source or actor.
// `n` names the audit row (its id is a UUID).
const olderBan = (n: number, changed_at: string): BanChange => ({
  id: `3f2c8a10-7b4e-4c1d-9e2a-5d6f000000${n}`,
  banned: true,
  kind: null,
  until: null,
  reason: null,
  changed_by: null,
  changed_at,
  version: null,
  source: null,
});

test("a change from the ban API shows its kind, end, actor, reason, source and version", async () => {
  expect(text(await render([staffBan]))).toBe(
    " Recent changes Timed ban until 16/01/2027 00:00 09/12/2026 10:00 · staff-7 Abusive messages to a vendor Source: admin_ban · version 4 ",
  );
});

test("an older ban with a null version, reason, source and actor says what was not recorded", async () => {
  expect(text(await render([olderBan(12, "2026-11-02T01:00:00Z")]))).toBe(
    " Recent changes Banned 02/11/2026 08:00 · actor not recorded No reason recorded. Source not recorded ",
  );
  expect(text(await render([olderBan(12, "2026-11-02T01:00:00Z")], "lo"))).toBe(
    " ການປ່ຽນແປງຫຼ້າສຸດ ຖືກແບນ 02/11/2026 08:00 · ບໍ່ໄດ້ບັນທຶກຜູ້ປ່ຽນ ບໍ່ໄດ້ບັນທຶກເຫດຜົນ. ບໍ່ໄດ້ບັນທຶກແຫຼ່ງທີ່ມາ ",
  );
});

// Rendering only: renderToString never reconciles keys, so the `id` key is proven by the e2e unban
// case (with `version` as the key, the re-read list shows an older row twice).
test("two rows with the same null version each say what was not recorded, and an unban reads as one", async () => {
  const unban: BanChange = { ...olderBan(14, "2026-11-20T01:00:00Z"), banned: false, reason: "Appeal accepted" };
  const html = await render([unban, olderBan(13, "2026-11-10T01:00:00Z"), olderBan(12, "2026-11-02T01:00:00Z")]);
  expect(html.match(/<li/g)).toHaveLength(3);
  expect(text(html)).toBe(
    " Recent changes" +
      " Unbanned 20/11/2026 08:00 · actor not recorded Appeal accepted Source not recorded" +
      " Banned 10/11/2026 08:00 · actor not recorded No reason recorded. Source not recorded" +
      " Banned 02/11/2026 08:00 · actor not recorded No reason recorded. Source not recorded ",
  );
  expect(html).not.toContain("null");
});
