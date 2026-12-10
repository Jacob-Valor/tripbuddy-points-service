import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0044 part 1: the Founding Creators page reads intent 0041's list (real cmd/admin, as
// points_admin) with basis=founding; identity's invite page is not configured, so Invite is disabled.
for (const lang of ["en", "lo"] as const) {
  test(`founding creators page renders from the staff API without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-founding-${lang}`, ["bp.read"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const list = page.waitForResponse((r) => r.url().includes("/api/v1/admin/creators?") && r.status() === 200);
    const name = lang === "en" ? "Founding Creators" : "ຄຣີເອເຕີຜູ້ບຸກເບີກ";
    await page.locator("#sidebar").getByRole("link", { name }).click();
    expect(new URL((await list).url()).searchParams.get("basis")).toBe("founding");
    await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    await expect(page.getByText(lang === "en" ? /^\d+ of 10$/ : /^\d+ ຈາກ 10$/)).toBeVisible();
    await expect(page.getByRole("button", { name: lang === "en" ? "Invite" : "ເຊີນ" })).toBeDisabled();
    await expect(page.getByRole("link", { name: lang === "en" ? "Invite" : "ເຊີນ" })).toHaveCount(0);
    expect(errors).toEqual([]);
  });
}
