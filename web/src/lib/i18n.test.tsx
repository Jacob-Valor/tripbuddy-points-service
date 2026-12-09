import { expect, test } from "bun:test";
import { renderToString } from "react-dom/server";
import { I18nProvider, loadDict, savedLang, useI18n } from "./i18n";

const storage = (lang: string | null) => ({ getItem: () => lang });
const Probe = () => useI18n().t("nav.overview");

test("Lao unless English was saved", () => {
  expect(savedLang(storage(null))).toBe("lo");
  expect(savedLang(storage("fr"))).toBe("lo");
  expect(savedLang(storage("en"))).toBe("en");
});

test("each language loads its own dictionary", async () => {
  expect((await loadDict("lo"))["nav.overview"]).toBe("ພາບລວມ");
  expect((await loadDict("en"))["nav.overview"]).toBe("Overview");
});

// main.tsx loads the dictionary before the first render, so that render already has the words.
test("the first render shows the loaded language, not its keys", async () => {
  const dict = await loadDict("lo");
  const html = renderToString(
    <I18nProvider lang="lo" dict={dict}>
      <Probe />
    </I18nProvider>,
  );
  expect(html).toBe("ພາບລວມ");
});
