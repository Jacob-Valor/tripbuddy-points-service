import { useEffect, useState } from "react";

// Three ways to show the sidebar (spec §3): a drawer on phones (≤600 px), an icon rail on
// 601–1099 px or when staff collapse it, the full sidebar otherwise. The collapse choice is
// remembered in this browser.
export type SidebarMode = "full" | "rail" | "drawer";
const KEY = "bp-sidebar";

const phone = () => matchMedia("(max-width: 600px)");
const narrow = () => matchMedia("(max-width: 1099px)");

export function useSidebarMode(): { mode: SidebarMode; canCollapse: boolean; collapsed: boolean; toggle: () => void } {
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem(KEY) === "collapsed");
  const [, rerender] = useState(0);
  useEffect(() => {
    const queries = [phone(), narrow()];
    const onChange = () => rerender((n) => n + 1);
    for (const q of queries) q.addEventListener("change", onChange);
    return () => {
      for (const q of queries) q.removeEventListener("change", onChange);
    };
  }, []);
  const isPhone = phone().matches;
  const isNarrow = narrow().matches;
  return {
    mode: isPhone ? "drawer" : isNarrow || collapsed ? "rail" : "full",
    canCollapse: !isPhone && !isNarrow,
    collapsed,
    toggle: () =>
      setCollapsed((c) => {
        try {
          localStorage.setItem(KEY, c ? "full" : "collapsed");
        } catch {}
        return !c;
      }),
  };
}
