package ui

import (
	"fmt"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// appPage draws a screen as an app: one slim top bar of the project and its screens, then the screen's own
// composition. The active screen is underlined in the primary colour and nothing else is decoration.
func (c *mockCtx) appPage() (css, body string) {
	return appCSS, fmt.Sprintf(`<div class="app"><header class="tb" data-k="topbar">%s<nav aria-label="Screens">%s</nav></header><main class="mn">%s</main></div>`,
		c.brandMark(), c.nav(""), c.composeScreen())
}

// isApp reports whether the factory chose the app template (or one the UI does not know).
func (c *mockCtx) isApp() bool {
	switch c.spec.Template {
	case rolecontext.TemplateCountdown, rolecontext.TemplateLanding, rolecontext.TemplateMobileApp, rolecontext.TemplateGame,
		rolecontext.TemplatePortfolio, rolecontext.TemplateBlog, rolecontext.TemplateEcommerce:
		return false
	}
	return true
}

// appCSS styles the frame and every layout with the design's variables; it holds no colour of its own. Spacing is a
// scale of .25 / .5 / .75 / 1 / 1.5 / 2 / 3rem and one radius.
const appCSS = `
:root{--r:.625rem;--kerb:repeating-linear-gradient(-63.435deg,var(--primary) 0 6px,var(--p-soft) 6px 12px);--kerb-bad:repeating-linear-gradient(-63.435deg,var(--bad) 0 6px,transparent 6px 12px);--chq:conic-gradient(var(--chq-c) 25%,transparent 0 50%,var(--chq-c) 0 75%,transparent 0);--mono:` + monoStack + `}
@keyframes kerb-run{to{background-position:0 26.833px}}
@media(prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important;scroll-behavior:auto!important}}
.app{min-height:100vh;display:flex;flex-direction:column;background:var(--bg);color:var(--text);font-family:var(--font);font-size:15px;line-height:1.5}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.ic{width:1rem;height:1rem;flex:none}
.brand{display:inline-flex;align-items:center;gap:.75rem;min-width:0;font-weight:600;letter-spacing:-.01em}
.brand i{display:grid;place-items:center;flex:none;width:1.75rem;height:1.75rem;border-radius:.5rem;background:var(--primary);color:var(--on-p);font-size:.85rem;font-style:normal;font-weight:700}
.brand span{white-space:nowrap}
.tb{position:sticky;top:0;z-index:5;display:flex;align-items:stretch;gap:2rem;height:3.5rem;padding:0 clamp(1rem,4vw,2.5rem);overflow-x:auto;background:var(--bg);border-bottom:1px solid var(--line)}
.tb .brand{align-self:center;flex:none}
.tb nav{display:flex;flex:none;flex-wrap:nowrap;gap:.25rem}
.tb nav a{position:relative;flex:none;display:flex;align-items:center;padding:0 .75rem;border:0;border-radius:0;background:none;opacity:1;color:var(--muted);font-size:.9rem;font-weight:500;white-space:nowrap}
.tb nav a:hover,.tb nav a.on{border:0;background:none;color:var(--text)}
.tb nav a.on::after{content:"";position:absolute;left:.75rem;right:.75rem;bottom:-1px;height:2px;background:var(--primary)}
.mn{flex:1;padding:clamp(1.5rem,4vw,3rem) clamp(1rem,4vw,2.5rem) 4rem}
.page{width:100%;max-width:72rem;margin:0 auto;display:flex;flex-direction:column;gap:2rem;container-type:inline-size}
.page.narrow{max-width:44rem}
.ph{display:flex;flex-wrap:wrap;align-items:flex-end;justify-content:space-between;gap:1rem 2rem}
.ph h1{margin-top:.25rem;font-size:clamp(1.6rem,1.1rem + 1.6vw,2.1rem);font-weight:600;line-height:1.15;letter-spacing:-.02em}
.eyb{color:var(--muted);font-size:.85rem}
.sub{margin-top:.5rem;max-width:42rem;color:var(--muted)}
.app .btn{display:inline-flex;align-items:center;gap:.5rem;padding:.6rem 1.1rem;border-radius:var(--r);background:var(--primary);color:var(--on-p);box-shadow:none;font-size:.9rem;font-weight:600;letter-spacing:0;transform:none}
.app .btn:hover{filter:brightness(1.08)}
.rows{list-style:none;border-top:1px solid var(--line)}
.row{position:relative;display:flex;align-items:flex-start;gap:1rem;padding:1rem 0;border-bottom:1px solid var(--line)}
.rt{flex:1;min-width:0}.rt b{display:block;font-weight:500}.rt small{display:block;margin-top:.125rem;color:var(--muted);font-size:.875rem}
.meta{display:inline-flex;align-items:center;gap:.5rem;max-width:45%;color:var(--muted);font-size:.875rem;text-align:right;font-variant-numeric:tabular-nums}
.row>.meta{margin-left:auto}
.num{font-family:var(--mono);font-size:.8rem}
.mk{display:grid;place-items:center;flex:none;width:1.125rem;height:1.125rem;margin-top:.2rem;border:1.5px solid var(--muted);border-radius:50%;color:var(--on-ok)}
.mk svg{width:.7rem;height:.7rem}
.s-done .mk{border-color:var(--ok);background:var(--ok)}
.s-done .rt b{color:var(--muted)}
.s-done .meta{color:var(--ok)}
.s-active .mk{border-color:var(--primary);background:radial-gradient(circle,var(--primary) 3px,transparent 3.5px)}
.s-bad .meta{color:var(--bad)}
.s-bad .mk{border-color:var(--bad)}
.flag{display:inline-block;width:.8rem;height:.8rem;border:1px solid var(--muted);background-image:conic-gradient(var(--text) 25%,transparent 0 50%,var(--text) 0 75%,transparent 0);background-size:6px 6px}
.s-now,.s-bad{padding-left:1rem}
.row.s-now::before,.row.s-bad::before,.q.hot::before{content:"";position:absolute;background-image:var(--kerb);animation:kerb-run 1.1s linear infinite}
.row.s-now::before,.row.s-bad::before{left:0;top:.75rem;bottom:.75rem;width:3px}
.row.s-bad::before{background-image:var(--kerb-bad);animation-duration:.8s}
.compose{display:flex;align-items:center;gap:.75rem;padding-bottom:1rem;border-bottom:1px solid var(--line);color:var(--muted)}
.compose .in{flex:1;min-width:0}
.cols{display:grid;grid-template-columns:repeat(auto-fit,minmax(16rem,1fr));gap:2rem}
.col h3,.q h3{display:flex;align-items:baseline;justify-content:space-between;gap:.75rem;padding-bottom:.75rem;border-bottom:1px solid var(--line);font-size:.9rem;font-weight:600}
.col .n{color:var(--muted);font-weight:400;font-variant-numeric:tabular-nums}
.col ul,.q ul{list-style:none}
.card{position:relative;padding:.75rem 0;border-bottom:1px solid var(--line)}
.card b{display:block;font-weight:500}.card small{display:block;color:var(--muted);font-size:.875rem}.card .meta{margin-top:.25rem;max-width:none;text-align:left}
.matrix{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1px;overflow:hidden;border:1px solid var(--line);border-radius:var(--r);background:var(--line)}
.q{position:relative;min-height:15rem;padding:1.25rem 1.5rem;background:var(--bg)}
.q h3{flex-direction:column;gap:0;padding-bottom:.5rem}
.q h3 small{color:var(--muted);font-size:.8rem;font-weight:400}
.q.hot::before{left:0;right:0;top:0;height:3px}
.q .card:last-child{border-bottom:0}
.cal{display:grid;grid-template-columns:3.5rem minmax(0,1fr)}
.hrs,.day{position:relative}
.hrs span{position:absolute;right:.75rem;transform:translateY(-50%);color:var(--muted);font:500 .75rem var(--mono)}
.day{list-style:none;background-image:repeating-linear-gradient(to bottom,var(--line) 0 1px,transparent 1px var(--hh))}
.slot{position:absolute;display:flex;flex-direction:column;gap:.125rem;overflow:hidden;padding:.5rem .75rem;border-radius:.375rem;background:var(--field);box-shadow:inset 2px 0 0 var(--muted),inset 0 0 0 1px var(--line)}
.slot.short{justify-content:center;padding-top:.125rem;padding-bottom:.125rem}
.slot .sh{display:flex;align-items:baseline;justify-content:space-between;gap:.75rem}
.slot b{font-weight:500}.slot small{color:var(--muted);font-size:.875rem}
.slot .meta{flex:none}
.slot.s-now{box-shadow:inset 2px 0 0 var(--primary),inset 0 0 0 1px var(--line)}.slot.s-bad{box-shadow:inset 2px 0 0 var(--bad),inset 0 0 0 1px var(--line)}.slot.s-done{box-shadow:inset 2px 0 0 var(--ok),inset 0 0 0 1px var(--line)}
.agenda{list-style:none;border-top:1px solid var(--line)}
.agenda li{position:relative;display:grid;grid-template-columns:8rem minmax(0,1fr);gap:1rem;padding:1rem 0;border-bottom:1px solid var(--line)}
.agenda time{color:var(--muted);font-size:.875rem}
.fin{display:grid;grid-template-columns:minmax(0,1fr);gap:2rem}
.sum{display:flex;flex-wrap:wrap;align-items:baseline;gap:.25rem .75rem;color:var(--muted)}
.sum b{color:var(--text);font:600 2.25rem var(--mono);font-variant-numeric:tabular-nums;letter-spacing:-.02em}
.sum .bar{flex-basis:100%}
.mtr .hd{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:.25rem 1rem}
.mtr .meta{max-width:none}
.bar{height:4px;margin-top:.75rem;overflow:hidden;border-radius:2px;background:var(--field)}
.bar i{display:block;height:100%;border-radius:2px;background:linear-gradient(90deg,var(--p-soft),var(--primary))}.bar i.over{background:var(--bad)}
.form{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1.5rem}
.fld.tall,.acts{grid-column:1/-1}
.lbl{display:block;margin-bottom:.5rem;font-size:.875rem;font-weight:500}
.inp{min-height:2.75rem;padding:.65rem .85rem;border:1px solid var(--line);border-radius:var(--r);color:var(--muted)}
.tall .inp{min-height:7rem}
.fld small{display:block;margin-top:.375rem;color:var(--muted);font-size:.8rem}
.detail{display:grid;grid-template-columns:minmax(0,1fr);gap:3rem}
.prose{max-width:40rem;font-size:1.2rem;line-height:1.6}
.thread h2{margin-bottom:.75rem;font-size:.9rem;font-weight:600}
.thread .compose{margin-top:1rem;padding:.75rem 0 0;border:0}
.av{display:grid;place-items:center;flex:none;width:2rem;height:2rem;border-radius:50%;background:var(--field);font-size:.85rem;font-weight:600}
.set .meta,.val{color:var(--muted);font-size:.875rem}
.sw{position:relative;flex:none;width:2.5rem;height:1.5rem;border:1px solid var(--line);border-radius:999px}
.sw::after{content:"";position:absolute;top:3px;left:3px;width:1rem;height:1rem;border-radius:50%;background:var(--muted)}
.sw.on{border-color:var(--primary);background:var(--primary)}.sw.on::after{left:auto;right:3px;background:var(--on-p)}
.feat{padding:0 0 2rem;border-bottom:1px solid var(--line)}
.feat h2{margin:.25rem 0 .5rem;max-width:36rem;font-size:clamp(1.35rem,1rem + 1vw,1.75rem);font-weight:600;line-height:1.15;letter-spacing:-.02em}
.lede{max-width:38rem;color:var(--muted);font-size:1.05rem}
.more{display:inline-flex;align-items:center;gap:.5rem;margin-top:1rem;color:var(--primary);font-weight:500}
.posts{display:grid;grid-template-columns:repeat(auto-fit,minmax(18rem,1fr));gap:0 3rem}
.post{padding:1.5rem 0;border-bottom:1px solid var(--line)}
.post h3{margin:.25rem 0 .375rem;font-size:1.2rem;font-weight:600;line-height:1.3}
@container (min-width:56rem){.fin{grid-template-columns:minmax(16rem,1fr) 2fr;gap:4rem;align-items:start}.detail{grid-template-columns:minmax(0,3fr) minmax(0,2fr)}}
@container (max-width:36rem){.form,.matrix{grid-template-columns:minmax(0,1fr)}.agenda li{grid-template-columns:minmax(0,1fr);gap:.25rem}.q{min-height:0}}
`
