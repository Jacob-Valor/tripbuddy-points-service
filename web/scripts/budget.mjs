// First-screen budget (AdminDashboard §4.5): the JS and CSS that index.html loads, gzipped, must
// stay under BUDGET_KB. Route chunks load later and are not counted.
import { readFileSync } from "node:fs";
import { gzipSync } from "node:zlib";

const BUDGET_KB = 150;
const html = readFileSync("dist/index.html", "utf8");
const files = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g)].map((m) => m[1]);
if (files.length === 0) throw new Error("no assets referenced by dist/index.html");
const kb = files.reduce((sum, f) => sum + gzipSync(readFileSync(`dist/${f}`)).length, 0) / 1024;
console.log(`first screen: ${kb.toFixed(1)} KB gzip (${files.join(", ")}), budget ${BUDGET_KB} KB`);
if (kb > BUDGET_KB) process.exit(1);
