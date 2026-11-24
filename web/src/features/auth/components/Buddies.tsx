import { useEffect, useRef } from "react";
import { nextBlink } from "./blink";

const BUDDIES = ["momo", "taro", "juni", "nobu", "ruki", "bloo"] as const;

// The six TripBuddy buddies on the sign-in card (spec §6). Each loads its idle and blink animations
// once, stacked, and a blink only swaps which one is visible: destroying and reloading an animation
// left the box blank for a frame or two. lottie-web loads after the form is on screen (dynamic
// import, outside the first-screen budget); if it fails the row stays empty.
export function Buddies() {
  const row = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const visible = () => document.visibilityState === "visible";
    let cancelled = false;
    const stops: (() => void)[] = [];

    import("lottie-web/build/player/lottie_light")
      .then(({ default: lottie }) => {
        const boxes = row.current?.children;
        if (cancelled || !boxes) return;
        BUDDIES.forEach((name, i) => {
          const box = boxes[i] as HTMLElement;
          const layer = (kind: "idle" | "blink", loop: boolean) => {
            const el = document.createElement("div");
            el.className = "absolute inset-0";
            box.append(el);
            const anim = lottie.loadAnimation({
              container: el,
              renderer: "svg",
              loop,
              autoplay: false,
              path: `/lottie/buddies/${name}_${kind}.json`,
            });
            return { el, anim };
          };
          const idle = layer("idle", true);
          const blink = layer("blink", false);
          blink.el.style.visibility = "hidden";
          let ready = 0;
          let loops = 0;
          const onReady = () => {
            if (++ready < 2) return;
            // Start each buddy at a different point of its loop so they never blink together.
            idle.anim.goToAndStop(Math.round((idle.anim.totalFrames * i) / BUDDIES.length), true);
            box.style.opacity = "1";
            if (!reduce && visible()) idle.anim.play();
          };
          idle.anim.addEventListener("DOMLoaded", onReady);
          blink.anim.addEventListener("DOMLoaded", onReady);
          idle.anim.addEventListener("loopComplete", () => {
            if (!nextBlink({ loops: ++loops, reduce, visible: visible() })) return;
            idle.anim.goToAndStop(0, true);
            blink.anim.goToAndStop(0, true);
            blink.el.style.visibility = "visible";
            idle.el.style.visibility = "hidden";
            blink.anim.play();
          });
          blink.anim.addEventListener("complete", () => {
            idle.anim.goToAndStop(0, true);
            idle.el.style.visibility = "visible";
            blink.el.style.visibility = "hidden";
            if (!reduce && visible()) idle.anim.play();
          });
          const onVisibility = () => {
            const showing = blink.el.style.visibility === "visible" ? blink.anim : idle.anim;
            if (visible() && !reduce && ready === 2) showing.play();
            else showing.pause();
          };
          document.addEventListener("visibilitychange", onVisibility);
          stops.push(() => {
            document.removeEventListener("visibilitychange", onVisibility);
            idle.anim.destroy();
            blink.anim.destroy();
          });
        });
      })
      .catch(() => {});

    return () => {
      cancelled = true;
      for (const stop of stops) stop();
    };
  }, []);

  return (
    <div ref={row} aria-hidden className="grid w-full grid-cols-6 gap-1 px-2">
      {BUDDIES.map((b) => (
        <div key={b} className="relative aspect-square opacity-0 transition-opacity duration-300 motion-reduce:transition-none" />
      ))}
    </div>
  );
}
