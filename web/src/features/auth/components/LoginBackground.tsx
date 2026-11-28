import { useEffect, useRef, useState } from "react";

// Sign-in backdrop (spec §6): faint contour lines, like a hiking map, under one dotted travel
// route from pin to pin. Every line enters and leaves the screen (the SVG is cropped to the
// window's shape, so "behind the card" is not a safe place for a line to stop). Strokes keep
// their pixel width at any window size. Motion: route dots drift, one dot travels the route, pins
// bob 3 px. Off under Reduce Motion; paused while the page is hidden.

// Pin tips sit on the route: bottom-left (160,736), top-right (1282,234).
const ROUTE =
  "M-60 860 C40 800 110 752 160 736 C250 706 300 620 420 600 C560 576 620 760 760 790 C900 820 990 560 1080 340 C1120 250 1200 236 1282 234 C1360 232 1430 150 1520 60";

// Contour rings around a centre, gently wobbled, like a hiking map.
function contours(cx: number, cy: number, rings: number, step: number, seed: number): string[] {
  return Array.from({ length: rings }, (_, k) => {
    const r = 60 + k * step;
    const pts = Array.from({ length: 48 }, (_, i) => {
      const a = (i / 48) * Math.PI * 2;
      const wob = 1 + 0.08 * Math.sin(3 * a + seed + k * 0.35) + 0.05 * Math.sin(5 * a - seed * 1.7 + k * 0.2);
      return [cx + Math.cos(a) * r * wob * 1.25, cy + Math.sin(a) * r * wob] as const;
    });
    // Closed Catmull-Rom spline through the points, as cubic Béziers.
    const p = (i: number) => pts[(i + pts.length) % pts.length] as readonly [number, number];
    let d = `M${p(0)[0].toFixed(1)} ${p(0)[1].toFixed(1)}`;
    for (let i = 0; i < pts.length; i++) {
      const [x0, y0] = p(i - 1);
      const [x1, y1] = p(i);
      const [x2, y2] = p(i + 1);
      const [x3, y3] = p(i + 2);
      d += ` C${(x1 + (x2 - x0) / 6).toFixed(1)} ${(y1 + (y2 - y0) / 6).toFixed(1)} ${(x2 - (x3 - x1) / 6).toFixed(1)} ${(y2 - (y3 - y1) / 6).toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}`;
    }
    return d;
  });
}
const TOPO = [...contours(120, 820, 9, 46, 0.4), ...contours(1360, 90, 8, 48, 2.1), ...contours(1260, 900, 4, 44, 4.2)];

export function LoginBackground() {
  const svg = useRef<SVGSVGElement>(null);
  const [reduce] = useState(() => matchMedia("(prefers-reduced-motion: reduce)").matches);

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === "visible") svg.current?.unpauseAnimations();
      else svg.current?.pauseAnimations();
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, []);

  const thin = { vectorEffect: "non-scaling-stroke" as const };
  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 overflow-hidden">
      <svg
        ref={svg}
        aria-hidden="true"
        className="absolute inset-0 size-full"
        viewBox="0 0 1440 900"
        preserveAspectRatio="xMidYMid slice"
        fill="none"
      >
        <g stroke="var(--line-strong)" strokeWidth={1} opacity={0.7} {...thin}>
          {TOPO.map((d) => (
            <path key={d.slice(0, 24)} d={d} {...thin} />
          ))}
        </g>
        <g className="text-muted" opacity={0.55}>
          <path
            id="route"
            d={ROUTE}
            stroke="currentColor"
            strokeWidth={3}
            strokeDasharray="0 12"
            strokeLinecap="round"
            className="motion-safe:animate-route-drift"
            {...thin}
          />
          <g fill="var(--bg)" stroke="currentColor" strokeWidth={2} {...thin}>
            <circle cx="420" cy="600" r="7" />
            <circle cx="1080" cy="340" r="7" />
            <g className="origin-bottom motion-safe:animate-pin-bob [transform-box:fill-box]">
              <path d="M1258 196c0-14 11-24 24-24s24 10 24 24c0 18-24 38-24 38s-24-20-24-38z" />
              <circle cx="1282" cy="196" r="7" />
            </g>
            <g className="origin-bottom [animation-delay:-1.6s] motion-safe:animate-pin-bob [transform-box:fill-box]">
              <path d="M140 704c0-12 9-20 20-20s20 8 20 20c0 15-20 32-20 32s-20-17-20-32z" />
              <circle cx="160" cy="704" r="6" />
            </g>
          </g>
          {!reduce && (
            <circle r="5" fill="var(--ink-2)" stroke="var(--bg)" strokeWidth={3} {...thin}>
              <animateMotion dur="36s" repeatCount="indefinite">
                <mpath href="#route" />
              </animateMotion>
            </circle>
          )}
        </g>
      </svg>
    </div>
  );
}
