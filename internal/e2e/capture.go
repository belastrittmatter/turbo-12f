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
	Scenario string `json:"scenario"`
	Step     string `json:"step"`
	Screen   string `json:"screen"`
	Viewport string `json:"viewport"`
	File     string `json:"file"`
	SHA256   string `json:"sha256"`
	Stable   bool   `json:"stable"`
	Unstyled bool   `json:"unstyled,omitempty"`
	Overflow bool   `json:"overflow,omitempty"`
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
import { appendFileSync, mkdirSync, writeFileSync } from 'node:fs';
import { createBdd } from 'playwright-bdd';

const SCREENS: { id: string; term: string }[] = %s;
const VIEWPORTS: { width: number; height: number }[] = %s;
const FROZEN_TIME = new Date('%s');
const OUT = '%s';
const SETTLE_MS = %d;

const { Before, AfterStep } = createBdd();
const capturePoints = new Map<string, number>();

Before(async ({ page }) => {
  await page.clock.setFixedTime(FROZEN_TIME);
});

AfterStep(async ({ page, $step, $testInfo }) => {
  const title = $step.title.toLowerCase();
  const hits = SCREENS.filter((s) => title.includes(s.term.toLowerCase()));
  if (hits.length === 0) {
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
      const options = { fullPage: true, animations: 'disabled', caret: 'hide' } as const;
      let first = await page.screenshot(options);
      let second = await page.screenshot(options);
      const settleBy = Date.now() + SETTLE_MS;
      while (!first.equals(second) && Date.now() < settleBy) {
        first = second;
        second = await page.screenshot(options);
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
        unstyled: layout.unstyled,
        overflow: layout.overflow,
      };
      appendFileSync(` + "`${OUT}/shots.jsonl`" + `, JSON.stringify(shot) + '\n');
    }
  }
  if (original) {
    await page.setViewportSize(original);
  }
});
`
