import { useEffect, useRef, useState } from "react";

// Sign-in backdrop (spec §6): a dot grid fading out from the centre and a travel route that runs
// from one map pin, through its stops and behind the card, to the other pin, plus a fainter second
// route. Strokes and dots keep their pixel size at any window size (non-scaling stroke, a dot
// pattern in screen pixels), so nothing turns into ragged dashes or specks. Motion is slow and
// quiet: the route's dots drift, one dot travels each route, pins bob 3 px. Off under Reduce
// Motion; paused while the page is hidden.
const ROUTE_A =
  "M-40 820 C40 790 110 752 160 736 C250 706 300 620 420 600 C560 576 620 760 760 790 C900 820 990 560 1080 340 C1120 250 1200 236 1282 234 C1360 232 1420 170 1500 110";
const ROUTE_B = "M-40 160 C120 210 240 120 380 170 C480 205 560 300 700 250";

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

  const route = {
    stroke: "currentColor",
    strokeWidth: 3,
    // A 12 px period, the same as the drift keyframe's offset, so the loop has no jump.
    strokeDasharray: "0 12",
    strokeLinecap: "round" as const,
    vectorEffect: "non-scaling-stroke" as const,
    className: "motion-safe:animate-route-drift",
  };
  const outline = { stroke: "currentColor", strokeWidth: 2, vectorEffect: "non-scaling-stroke" as const };

  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 overflow-hidden">
      {/* Dots in screen pixels: crisp at every zoom, unlike a scaled CSS gradient. */}
      <svg
        aria-hidden="true"
        className="absolute inset-0 size-full text-line-strong mask-[radial-gradient(ellipse_80%_75%_at_50%_50%,black_35%,transparent_85%)]"
      >
        <defs>
          <pattern id="login-dots" width="24" height="24" patternUnits="userSpaceOnUse">
            <circle cx="12" cy="12" r="1" fill="currentColor" />
          </pattern>
        </defs>
        <rect width="100%" height="100%" fill="url(#login-dots)" />
      </svg>
      <svg
        ref={svg}
        aria-hidden="true"
        className="absolute inset-0 size-full text-muted opacity-50 max-[600px]:opacity-30"
        viewBox="0 0 1440 900"
        preserveAspectRatio="xMidYMid slice"
        fill="none"
      >
        <path id="route-a" d={ROUTE_A} {...route} />
        <path id="route-b" d={ROUTE_B} {...route} opacity=".6" />
        <g fill="var(--surface)" {...outline}>
          <circle cx="420" cy="600" r="7" />
          <circle cx="1080" cy="340" r="7" />
          <circle cx="380" cy="170" r="6" opacity=".8" />
        </g>
        <g fill="var(--surface)" {...outline}>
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
          <g fill="var(--ink-2)" stroke="var(--bg)" strokeWidth="3" vectorEffect="non-scaling-stroke">
            <circle r="5">
              <animateMotion dur="36s" repeatCount="indefinite">
                <mpath href="#route-a" />
              </animateMotion>
            </circle>
            <circle r="4">
              <animateMotion dur="22s" begin="-7s" repeatCount="indefinite">
                <mpath href="#route-b" />
              </animateMotion>
            </circle>
          </g>
        )}
      </svg>
    </div>
  );
}
