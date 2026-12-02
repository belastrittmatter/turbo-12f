package e2e

import (
	"encoding/json"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	FactoryDir    = Root + "/t12"
	CapturePath   = FactoryDir + "/capture.ts"
	ShotsDir      = "reports/ui-shots"
	ShotsIndex    = ShotsDir + "/shots.jsonl"
	FrozenTime    = "2026-01-01T09:00:00Z"
	SettleSeconds = 5
)

type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

var Viewports = []Viewport{{375, 812}, {768, 1024}, {1280, 800}}

type Shot struct {
	Scenario string         `json:"scenario"`
	Step     string         `json:"step"`
	Screen   string         `json:"screen"`
	Viewport string         `json:"viewport"`
	File     string         `json:"file"`
	SHA256   string         `json:"sha256"`
	Stable   bool           `json:"stable"`
	Masked   bool           `json:"masked,omitempty"`
	Unstyled bool           `json:"unstyled,omitempty"`
	Overflow bool           `json:"overflow,omitempty"`
	Axe      map[string]int `json:"axe,omitempty"`
}

func Screens(c spec.Change) []spec.Term {
	var out []spec.Term
	for _, t := range c.Glossary {
		if t.Screen != "" {
			out = append(out, t)
		}
	}
	return out
}

func Support(c spec.Change) map[string]string {
	type screen struct {
		ID   string `json:"id"`
		Term string `json:"term"`
	}
	screens := []screen{}
	for _, t := range Screens(c) {
		screens = append(screens, screen{t.Screen, oneLine(t.Term)})
	}
	sj, _ := json.Marshal(screens)
	vj, _ := json.Marshal(Viewports)
	return map[string]string{CapturePath: fmt.Sprintf(captureTS, sj, vj, FrozenTime, ShotsDir, SettleSeconds*1000)}
}

const captureTS = `// Written by the factory from the confirmed spec's screens (UI check capture). Do not edit it:
import { createHash } from 'node:crypto';
import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { createBdd } from 'playwright-bdd';

const SCREENS: { id: string; term: string }[] = %s;
const VIEWPORTS: { width: number; height: number }[] = %s;
const FROZEN_TIME = new Date('%s');
const OUT = '%s';
const SETTLE_MS = %d;
const MOTION = 'canvas, video';
// Sonner, Radix and react-toastify toast containers.
const TOAST_CSS = '[data-sonner-toaster], [data-radix-toast-viewport], .Toastify { visibility: hidden !important; }';

const AXE_SOURCE: string | null = (() => {
  try {
    return readFileSync(createRequire(process.cwd() + '/package.json').resolve('axe-core/axe.min.js'), 'utf8');
  } catch {
    return null;
  }
})();

const { Before, AfterStep } = createBdd();
const capturePoints = new Map<string, number>();

Before(async ({ page }) => {
  await page.clock.setFixedTime(FROZEN_TIME);
});

AfterStep(async ({ page, $step, $testInfo }) => {
  const title = $step.title.toLowerCase();
  const hits = SCREENS.filter((s) => title.includes(s.term.toLowerCase()));
  // A step that names several screens ("the nav shows Task Inbox, Eisenhower Matrix, ...") shows only one of them, so
  // each name would label the same page as another screen and fail UI check on screens the change never touched.
  if (hits.length !== 1) {
    return;
  }
  // A step can name a screen while another one is open ("daily tasks come first, in their Settings order" on Today's
  // Garden). When the page's title or main heading names a different screen and not this one, the step is not a
  // picture of this screen.
  const heading = (await page.evaluate(() => document.title + ' ' + Array.from(document.querySelectorAll('h1'), (h) => h.textContent ?? '').join(' ')).catch(() => '')).toLowerCase();
  const shown = SCREENS.filter((s) => heading.includes(s.term.toLowerCase()));
  if (shown.length > 0 && !shown.some((s) => hits.includes(s))) {
    return;
  }
  const scenario = $testInfo.tags.map((t) => t.replace(/^@/, '')).find((t) => /-SC-\d+$/.test(t)) ?? 'unknown';
  const point = (capturePoints.get($testInfo.testId) ?? 0) + 1;
  capturePoints.set($testInfo.testId, point);
  const original = page.viewportSize();
  mkdirSync(OUT, { recursive: true });
  $testInfo.setTimeout($testInfo.timeout + hits.length * VIEWPORTS.length * SETTLE_MS);
  for (const screen of hits) {
    for (const vp of VIEWPORTS) {
      await page.setViewportSize(vp);
      const layout = await page.evaluate(async () => {
        await document.fonts.ready;
        return {
          unstyled: document.styleSheets.length === 0,
          overflow: document.documentElement.scrollWidth > window.innerWidth,
        };
      });
      // A toast comes and goes on its own timers, which the frozen clock does not hold, so the same screen showed
      // a different toast frame run to run and failed the byte compare. Shots hide toasts; the screen behind them stays.
      const options = { fullPage: true, animations: 'disabled', caret: 'hide', style: TOAST_CSS } as const;
      let first = await page.screenshot(options);
      let second = await page.screenshot(options);
      const settleBy = Date.now() + SETTLE_MS;
      while (!first.equals(second) && Date.now() < settleBy) {
        first = second;
        second = await page.screenshot(options);
      }
      // A canvas (WebGL, Three.js) or a playing video repaints every frame, so no two shots of it are ever byte-identical
      // and no settle time helps. The factory does not stop the page's frame loop (pausing requestAnimationFrame would
      // also freeze the app code a step is waiting on); it covers those elements with a solid box and compares the rest.
      let masked = false;
      if (!first.equals(second) && (await page.locator(MOTION).count()) > 0) {
        const cover = { ...options, mask: [page.locator(MOTION)] } as const;
        const a = await page.screenshot(cover);
        const b = await page.screenshot(cover);
        if (a.equals(b)) {
          first = a;
          second = b;
          masked = true;
        }
      }
      let axe: Record<string, number> | undefined;
      if (AXE_SOURCE !== null) {
        try {
          await page.addScriptTag({ content: AXE_SOURCE });
          axe = await page.evaluate(async () => {
            const runner = (globalThis as unknown as { axe: { run: (c: Document, o: object) => Promise<{ violations: { impact?: string | null; nodes: unknown[] }[] }> } }).axe;
            const results = await runner.run(document, { resultTypes: ['violations'] });
            const counts: Record<string, number> = { critical: 0, serious: 0, moderate: 0, minor: 0 };
            for (const v of results.violations) {
              const impact = v.impact ?? 'minor';
              counts[impact] = (counts[impact] ?? 0) + v.nodes.length;
            }
            return counts;
          });
        } catch {
          axe = undefined;
        }
      }
      const file = ` + "`${scenario}--${String(point)}-${screen.id}--${String(vp.width)}x${String(vp.height)}.png`" + `;
      writeFileSync(` + "`${OUT}/${file}`" + `, first);
      const shot = {
        scenario,
        step: $step.title,
        screen: screen.id,
        viewport: ` + "`${String(vp.width)}x${String(vp.height)}`" + `,
        file,
        sha256: createHash('sha256').update(first).digest('hex'),
        stable: first.equals(second),
        masked: masked || undefined,
        unstyled: layout.unstyled,
        overflow: layout.overflow,
        axe,
      };
      appendFileSync(` + "`${OUT}/shots.jsonl`" + `, JSON.stringify(shot) + '\n');
    }
  }
  if (original) {
    await page.setViewportSize(original);
  }
});
`
