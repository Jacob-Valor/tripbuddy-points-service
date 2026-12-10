import { expect, test } from "bun:test";
import type { ReactNode } from "react";
import { renderToString } from "react-dom/server";
import { I18nProvider, type Lang, loadDict } from "../../lib/i18n";
import { FoundingCount, FoundingCreators, InviteButton } from "./components/FoundingCreators";

const render = async (node: ReactNode, lang: Lang = "en") =>
  renderToString(
    <I18nProvider lang={lang} dict={await loadDict(lang)}>
      {node}
    </I18nProvider>,
  );

test("the count is shown against the cap of 10", async () => {
  expect(await render(<FoundingCount n={3} />)).toContain("3 of 10");
  expect(await render(<FoundingCount n={3} />, "lo")).toContain("3 ຈາກ 10");
});

test("an empty list says so, with 0 of 10", async () => {
  const html = await render(<FoundingCreators rows={[]} inviteUrl="" />);
  expect(html).toContain("0 of 10");
  expect(html).toContain("No Founding Creator yet.");
  expect(html).not.toContain("<table");
});

test("with identity's invite URL, Invite opens it in a new tab", async () => {
  const html = await render(<InviteButton url="https://identity.tripbuddy.la/staff/founding-invites" />);
  expect(html).toContain('href="https://identity.tripbuddy.la/staff/founding-invites"');
  expect(html).toContain('target="_blank"');
  expect(html).toContain('rel="noopener noreferrer"');
  expect(html).not.toMatch(/<button|disabled=""|not available yet/);
});

test("without it, Invite is a disabled button that says why, never a link", async () => {
  for (const url of ["", undefined]) {
    const html = await render(<InviteButton url={url} />);
    expect(html).toMatch(/<button[^>]*disabled=""/);
    expect(html).not.toContain("<a ");
    expect(html).toContain("not available yet");
  }
});
