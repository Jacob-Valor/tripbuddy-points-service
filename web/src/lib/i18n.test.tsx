import { expect, test } from "bun:test";
import { renderToString } from "react-dom/server";
import { I18nProvider, loadDict, onceRetrying, savedLang, useI18n } from "./i18n";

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

test("a dictionary loads once", async () => {
  let calls = 0;
  const load = onceRetrying(async () => ++calls);
  expect(await load()).toBe(1);
  expect(await load()).toBe(1);
  expect(calls).toBe(1);
});

test("a failed load is retried on the next switch", async () => {
  let calls = 0;
  const load = onceRetrying(async () => {
    if (++calls === 1) throw new Error("chunk gone");
    return calls;
  });
  await expect(load()).rejects.toThrow("chunk gone");
  expect(await load()).toBe(2);
  expect(calls).toBe(2);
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
