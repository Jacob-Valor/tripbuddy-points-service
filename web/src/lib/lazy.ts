import { type ComponentType, lazy } from "react";

// For a component the screen can do without (the toaster): if its chunk fails to load it renders
// nothing, instead of React.lazy throwing into the root route's error UI.
export function lazyOptional<P extends object>(load: () => Promise<ComponentType<P>>) {
  return lazy(() =>
    load().then(
      (c) => ({ default: c }),
      () => ({ default: (_: P) => null }),
    ),
  );
}
