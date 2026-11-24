import { useEffect, useRef, useState } from "react";

// Sign-in backdrop (spec §6): a dot grid fading out from the centre and two dashed travel routes
// with stops and map pins, in the line colour. Motion is slow and quiet: dashes drift, one dot
// travels each route, pins bob 3 px. Off under Reduce Motion; paused while the page is hidden.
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

  const dash = "motion-safe:animate-route-drift";
  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 overflow-hidden">
      <div className="absolute inset-0 bg-[radial-gradient(var(--line-strong)_1.2px,transparent_1.6px)] bg-size-[24px_24px] mask-[radial-gradient(ellipse_70%_65%_at_50%_50%,black_30%,transparent_80%)]" />
      <svg
        ref={svg}
        aria-hidden="true"
        className="absolute inset-0 size-full text-line-strong max-[600px]:opacity-60"
        viewBox="0 0 1440 900"
        preserveAspectRatio="xMidYMid slice"
        fill="none"
      >
        <path
          id="route-a"
          className={dash}
          d="M-40 760 C 180 700, 260 560, 420 600 S 560 840, 760 820 S 1000 600, 1060 470 S 1080 340, 1080 340 S 1300 220, 1480 120"
          stroke="currentColor"
          strokeWidth="2"
          strokeDasharray="2 10"
          strokeLinecap="round"
        />
        <path
          id="route-b"
          className={dash}
          d="M-40 180 C 140 240, 220 120, 380 170 S 560 330, 700 250"
          stroke="currentColor"
          strokeWidth="2"
          strokeDasharray="2 10"
          strokeLinecap="round"
          opacity=".7"
        />
        <g fill="var(--surface)" stroke="currentColor" strokeWidth="2">
          <circle cx="420" cy="600" r="7" />
          <circle cx="1080" cy="340" r="7" />
          <circle cx="380" cy="170" r="6" />
        </g>
        <g stroke="currentColor" strokeWidth="2" fill="var(--surface)">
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
          <g fill="var(--ink-2)" stroke="var(--bg)" strokeWidth="3">
            <circle r="6">
              <animateMotion dur="32s" repeatCount="indefinite" rotate="auto">
                <mpath href="#route-a" />
              </animateMotion>
            </circle>
            <circle r="5">
              <animateMotion dur="20s" begin="-7s" repeatCount="indefinite">
                <mpath href="#route-b" />
              </animateMotion>
            </circle>
          </g>
        )}
      </svg>
    </div>
  );
}
