import { expect, test } from "bun:test";
import { Suspense } from "react";
import { prerender } from "react-dom/static";
import { lazyOptional } from "./lazy";

// Suspense boundaries leave <!--$--> markers; only the rendered elements matter here.
async function html(node: React.ReactNode): Promise<string> {
  const { prelude } = await prerender(node);
  return (await new Response(prelude).text()).replace(/<!--\/?\$-->/g, "");
}

test("an optional component renders once its chunk loads", async () => {
  const Hello = lazyOptional(async () => () => <b>hi</b>);
  expect(
    await html(
      <Suspense>
        <Hello />
      </Suspense>,
    ),
  ).toBe("<b>hi</b>");
});

test("a failed chunk renders nothing and the screen stays", async () => {
  const Gone = lazyOptional<object>(() => Promise.reject(new Error("chunk gone")));
  expect(
    await html(
      <main>
        screen
        <Suspense>
          <Gone />
        </Suspense>
      </main>,
    ),
  ).toBe("<main>screen</main>");
});
