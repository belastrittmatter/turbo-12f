package ui

import (
	"fmt"
	"strings"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// appPage draws a screen as an app: the design's frame (sidebar, top bar or sector track) around the screen's
// own composition. The frame carries the racing cues: the kerb marks where you are, the racing line the sectors
// already driven, the track dots those ahead, the 10px plum trim closes the page.
func (c *mockCtx) appPage() (css, body string) {
	shell := c.design.Shell
	if shell == shellSide && !c.isApp() {
		shell = shellTop
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="app shell-%s">`, shell)
	switch shell {
	case shellSide:
		fmt.Fprintf(&b, `<aside class="sd" data-k="sidebar">%s<nav aria-label="Screens">%s</nav></aside>`, c.brandMark(), c.nav(""))
	case shellTrack:
		b.WriteString(`<header class="tk" data-k="track">` + c.brandMark() + c.sectors() + `</header>`)
	default:
		fmt.Fprintf(&b, `<header class="tb" data-k="topbar">%s<nav aria-label="Screens">%s</nav></header>`, c.brandMark(), c.nav(""))
	}
	fmt.Fprintf(&b, `<div class="main"><main class="mn">%s</main><div class="trim" aria-hidden="true"></div></div></div>`, c.composeScreen())
	return appCSS, b.String()
}

// isApp reports whether the factory chose the app template (or one the UI does not know), whose frame is the app.
func (c *mockCtx) isApp() bool {
	switch c.spec.Template {
	case rolecontext.TemplateCountdown, rolecontext.TemplateLanding, rolecontext.TemplateMobileApp, rolecontext.TemplateGame,
		rolecontext.TemplatePortfolio, rolecontext.TemplateBlog, rolecontext.TemplateEcommerce:
		return false
	}
	return true
}

// sectors is the pit wall's navigation: the screens as numbered sectors of a track, the racing line drawn up to
// the one you are on and dots for those not reached yet.
func (c *mockCtx) sectors() string {
	var b strings.Builder
	b.WriteString(`<ol class="sec" aria-label="Screens">`)
	for i, s := range c.spec.Screens {
		state, cur := "next", ""
		switch {
		case i < c.idx:
			state = "done"
		case i == c.idx:
			state, cur = "here", ` aria-current="page"`
		}
		link := ""
		if i < len(c.spec.Screens)-1 {
			link = `<i class="link" aria-hidden="true"></i>`
		}
		fmt.Fprintf(&b, `<li class="%s"><a href="%s" data-screen="%s"%s><i class="pt" aria-hidden="true"></i><span>%02d %s</span></a>%s</li>`,
			state, esc(c.screenURL(s.ID)), esc(s.ID), cur, i+1, esc(s.Name), link)
	}
	b.WriteString(`</ol>`)
	return b.String()
}

// appCSS styles the app frame and every layout with the design's variables; it holds no colour of its own.
const appCSS = `
:root{--kerb:repeating-linear-gradient(-63.435deg,var(--primary) 0 6px,var(--p-soft) 6px 12px);--kerb-bad:repeating-linear-gradient(-63.435deg,var(--bad) 0 6px,transparent 6px 12px);--chq:conic-gradient(var(--chq-c) 25%,transparent 0 50%,var(--chq-c) 0 75%,transparent 0);--mono:` + monoStack + `}
@keyframes kerb-run{to{background-position:0 26.833px}}
@media(prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important;scroll-behavior:auto!important}}
.app a:focus-visible,.app button:focus-visible{outline:2px solid var(--primary);outline-offset:2px;border-radius:.4rem}
.app{min-height:100vh;display:flex;background:var(--bg);color:var(--text);font-family:var(--font)}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:650;letter-spacing:-.01em;min-width:0}
.brand i{display:grid;place-items:center;flex:none;width:1.9rem;height:1.9rem;border-radius:.55rem;background:var(--primary);color:var(--on-p);font-style:normal;font-weight:800}
.brand span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.app .btn{border-radius:.6rem;background:var(--primary);color:var(--on-p);box-shadow:none;padding:.55rem 1.1rem;font-size:.9rem;font-weight:600;letter-spacing:0;transform:none}
.app .btn:hover{filter:brightness(1.08)}
.shell-side{display:grid;grid-template-columns:232px minmax(0,1fr)}
.sd{position:sticky;top:0;align-self:start;height:100vh;display:flex;flex-direction:column;gap:1.5rem;padding:1.25rem .85rem;background:var(--surface);border-right:1px solid var(--line)}
.sd nav{display:flex;flex-direction:column;gap:.15rem}
.sd nav a{position:relative;padding:.55rem .75rem .55rem .95rem;border-radius:.6rem;font-size:.92rem;font-weight:500;color:var(--muted)}
.sd nav a:hover{background:var(--glass);color:var(--text)}
.sd nav a.on{background:var(--glass);color:var(--text)}
.sd nav a.on::before,.tb nav a.on::after{content:"";position:absolute;background-image:var(--kerb);animation:kerb-run 1.1s linear infinite}
.sd nav a.on::before{left:0;top:.4rem;bottom:.4rem;width:3px;border-radius:2px}
.shell-top,.shell-track{flex-direction:column}
.tb{position:sticky;top:0;z-index:5;display:flex;align-items:stretch;gap:1.5rem;padding:.55rem clamp(1rem,3vw,2rem);background:var(--surface);border-bottom:1px solid var(--line);overflow-x:auto}
.tb .brand{align-self:center}.tb nav{display:flex;gap:.25rem}
.tb nav a{position:relative;display:flex;align-items:center;padding:.45rem .8rem;font-size:.9rem;font-weight:500;color:var(--muted);white-space:nowrap}
.tb nav a{border:0;border-radius:0;opacity:1}
.tb nav a:hover,.tb nav a.on{background:none;color:var(--text)}
.tb nav a.on::after{left:.8rem;right:.8rem;bottom:-.55rem;height:3px;background-size:auto}
.tk{display:flex;align-items:center;gap:1.5rem;padding:.55rem clamp(1rem,3vw,2rem);background:var(--surface);border-bottom:1px solid var(--line);overflow-x:auto}
.sec{display:flex;align-items:center;flex:1;min-width:max-content;list-style:none}
.sec li{display:flex;align-items:center;gap:.5rem;flex:1}.sec li:last-child{flex:none}
.sec a{display:flex;align-items:center;gap:.5rem;font:500 .78rem var(--mono);white-space:nowrap;color:var(--muted)}
.sec .here a,.sec .done a{color:var(--text)}
.sec .pt{width:.7rem;height:.7rem;border-radius:50%;border:2px solid var(--plum);flex:none}
.sec .done .pt{background:var(--primary);border-color:var(--primary)}
.sec .here .pt{background:var(--primary);border-color:var(--primary);box-shadow:0 0 0 4px var(--p-soft)}
.sec .link{flex:1;min-width:1.25rem;height:4px;border-radius:2px;background-image:radial-gradient(circle,var(--plum) 1.25px,transparent 1.5px);background-size:8px 4px;background-repeat:repeat-x}
.sec .done .link{background-image:linear-gradient(90deg,var(--p-soft),var(--primary));height:3px}
.main{display:flex;flex-direction:column;min-width:0;flex:1;min-height:100vh}
.mn{flex:1;padding:clamp(1rem,3vw,2.25rem)}
.page{width:100%;max-width:76rem;margin:0 auto;display:flex;flex-direction:column;gap:1.25rem;container-type:inline-size}
.trim{height:10px;background:var(--plum)}
.ph{display:flex;flex-wrap:wrap;gap:1rem 1.5rem;align-items:flex-end;justify-content:space-between}
.ph h1{margin-top:.35rem;font-size:clamp(1.5rem,1rem + 1.6vw,2.15rem);line-height:1.12;font-weight:650;letter-spacing:-.02em}
.eyb{color:var(--muted);font-size:.85rem;font-weight:500}
.sub{margin-top:.5rem;max-width:46rem;color:var(--muted);font-size:.98rem}
.plum{height:2px;background:linear-gradient(90deg,var(--plum),transparent)}
.rows,.set,.mtr,.agenda,.thread ul{list-style:none}
.rows,.set{border:1px solid var(--line);border-radius:.75rem;background:var(--surface);overflow:hidden}
.row,.set li{position:relative;display:flex;align-items:center;gap:.85rem;padding:.8rem 1rem .8rem 1.1rem;border-top:1px solid var(--line)}
.row:first-child,.set li:first-child{border-top:0}
.rt{flex:1;min-width:0}.rt b{display:block;font-weight:600;font-size:.95rem}.rt small{display:block;margin-top:.1rem;color:var(--muted);font-size:.84rem}
.em{margin-right:.4rem}
.mk{display:grid;place-items:center;flex:none;width:1.2rem;height:1.2rem;border-radius:50%;border:1.5px solid var(--muted);font-size:.72rem;font-weight:800;color:var(--on-ok)}
.s-done .mk{background:var(--ok);border-color:var(--ok)}
.s-active .mk{border-color:var(--primary);background:radial-gradient(circle,var(--primary) 3px,transparent 3.5px)}
.s-now .mk{border-color:var(--primary)}
.s-bad .mk{border-color:var(--bad)}
.chip{display:inline-block;flex:none;max-width:100%;padding:.18rem .55rem;border:1px solid var(--line);border-radius:999px;color:var(--muted);font:500 .74rem var(--mono);font-variant-numeric:tabular-nums;white-space:nowrap}
.s-now .chip{color:var(--primary);border-color:var(--primary)}
.s-bad .chip{color:var(--bad);border-color:var(--bad)}
.s-done>.chip,.s-done .chip{color:var(--ok);border-color:var(--ok)}
.row.s-now::before,.row.s-bad::before,.col.hot::before{content:"";background-image:var(--kerb);animation:kerb-run 1.1s linear infinite}
.row.s-bad::before{background-image:var(--kerb-bad);animation-duration:.8s}
.row.s-now::before,.row.s-bad::before{position:absolute;left:0;top:0;bottom:0;width:4px}
.col.hot::before{display:block;height:4px}
.s-done{background-image:var(--chq);background-size:10px 10px}
.s-done .rt b{color:var(--muted)}
.compose{display:flex;align-items:center;gap:.6rem;padding:.5rem;border:1px solid var(--line);border-radius:.75rem;background:var(--surface)}
.compose .in{flex:1;min-width:0;padding:.55rem .75rem;border:1px dashed var(--line);border-radius:.5rem;background:var(--field);color:var(--muted);font-size:.92rem}
.cols{display:grid;grid-template-columns:repeat(auto-fit,minmax(15rem,1fr));gap:1rem;align-items:start}
.cols.mx{grid-template-columns:repeat(2,minmax(0,1fr))}
.col{border:1px solid var(--line);border-radius:.75rem;background:var(--surface);overflow:hidden}
.col h3{display:flex;align-items:center;justify-content:space-between;gap:.5rem;padding:.7rem .9rem;border-bottom:1px solid var(--line);font-size:.9rem;font-weight:650}
.col .n{font:500 .74rem var(--mono);color:var(--muted)}
.col ul{list-style:none;display:flex;flex-direction:column;gap:.5rem;padding:.6rem}
.card{display:flex;flex-direction:column;align-items:flex-start;gap:.2rem;padding:.7rem .8rem;border:1px solid var(--line);border-radius:.6rem;background:var(--field)}
.card b{font-size:.92rem;font-weight:600}.card small{color:var(--muted);font-size:.82rem}.card .chip{margin-top:.3rem}
.cal{display:grid;grid-template-columns:3.4rem minmax(0,1fr);padding:.9rem .75rem .9rem .25rem;border:1px solid var(--line);border-radius:.75rem;background:var(--surface)}
.hrs{position:relative}.hrs span{position:absolute;right:.6rem;transform:translateY(-50%);font:500 .72rem var(--mono);color:var(--muted)}
.day{position:relative;list-style:none;background-image:repeating-linear-gradient(to bottom,var(--line) 0 1px,transparent 1px var(--hh))}
.rail{position:absolute;left:.55rem;top:0;bottom:0;width:4px;background-image:radial-gradient(circle,var(--plum) 1.25px,transparent 1.5px);background-size:4px 8px}
.slot{position:absolute;display:flex;flex-direction:column;gap:.1rem;padding:.35rem .7rem;overflow:hidden;border:1px solid var(--line);border-left:4px solid var(--primary);border-radius:.5rem;background:var(--p-soft)}
.slot .sh{display:flex;align-items:center;justify-content:space-between;gap:.5rem;min-width:0}.slot b{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:.88rem;font-weight:600}.slot small{color:var(--muted);font-size:.8rem}.slot .chip{font-size:.7rem;padding:.05rem .45rem}
.slot .pt{position:absolute;left:-1.45rem;top:.55rem;width:.6rem;height:.6rem;border-radius:50%;background:var(--primary)}
.slot.s-done{background-image:var(--chq);background-color:var(--surface);border-left-color:var(--ok)}
.slot.s-now{border-left-color:var(--primary)}
.slot.s-bad{border-left-color:var(--bad)}
.agenda{display:flex;flex-direction:column;border:1px solid var(--line);border-radius:.75rem;background:var(--surface);padding:.5rem 1rem}
.agenda li{display:grid;grid-template-columns:7.5rem 1rem minmax(0,1fr);gap:.75rem;padding:.7rem 0}
.agenda time{font:500 .8rem var(--mono);color:var(--muted);padding-top:.15rem}
.agenda .pt{width:.6rem;height:.6rem;margin-top:.4rem;border-radius:50%;background:var(--primary)}
.sum{display:flex;flex-wrap:wrap;align-items:baseline;gap:.25rem 1rem;color:var(--muted)}
.sum b{color:var(--text);font:600 1.9rem var(--mono);font-variant-numeric:tabular-nums;letter-spacing:-.02em}
.mtr{display:grid;gap:.75rem;grid-template-columns:repeat(auto-fit,minmax(min(100%,24rem),1fr))}
.mtr li{display:flex;flex-direction:column;padding:.9rem 1rem;border:1px solid var(--line);border-radius:.75rem;background:var(--surface)}
.mtr .hd{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:.25rem 1rem}.mtr .hd b{font-weight:600}.mtr small{display:block;margin:.15rem 0 .7rem;color:var(--muted);font-size:.84rem}
.bar{height:.55rem;margin-top:auto;overflow:hidden;border:1px solid var(--line);border-radius:999px;background:var(--field)}
.bar i{display:block;height:100%;background:linear-gradient(90deg,var(--p-soft),var(--primary))}.bar i.over{background:var(--bad)}
.form{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,18rem),1fr));gap:1.1rem 1.25rem}
.fld.tall,.acts{grid-column:1/-1}
.lbl{display:block;margin-bottom:.35rem;font-size:.88rem;font-weight:600}
.inp{min-height:2.6rem;padding:.6rem .8rem;border:1px solid var(--line);border-radius:.55rem;background:var(--field);color:var(--muted);font-size:.92rem}
.tall .inp{min-height:6.5rem}
.fld small{display:block;margin-top:.3rem;color:var(--muted);font-size:.8rem}
.detail{display:flex;flex-direction:column;gap:1.5rem}
.prose{max-width:46rem;font-size:1.12rem;line-height:1.65}
.thread h2{margin-bottom:.4rem;font-size:.95rem;font-weight:650}
.cmt{display:flex;gap:.8rem;padding:.85rem 0;border-top:1px solid var(--line)}.cmt .chip{align-self:flex-start;margin-top:.35rem}
.av{display:grid;place-items:center;flex:none;width:2rem;height:2rem;border-radius:50%;background:var(--p-soft);color:var(--text);font-size:.85rem;font-weight:700}
.thread .compose{margin-top:.75rem}
.val{color:var(--muted);font:500 .82rem var(--mono)}
.sw{position:relative;flex:none;width:2.4rem;height:1.35rem;border:1px solid var(--line);border-radius:999px;background:var(--field)}
.sw::after{content:"";position:absolute;top:2px;left:2px;width:.95rem;height:.95rem;border-radius:50%;background:var(--muted)}
.sw.on{background:var(--primary);border-color:var(--primary)}.sw.on::after{left:auto;right:2px;background:var(--on-p)}
.shell-track{font-size:.92rem}
.shell-track .row,.shell-track .set li{padding:.5rem .9rem}.shell-track .mn{padding-top:1rem}
.shell-track .rt small{display:inline;margin-left:.6rem}
@container (max-width:560px){.cols.mx{grid-template-columns:1fr}.agenda li{grid-template-columns:1fr}.agenda .pt{visibility:hidden;height:0;margin:0}.cal{grid-template-columns:2.8rem minmax(0,1fr)}}
@media(max-width:760px){.shell-side{display:flex;flex-direction:column}.sd{position:static;height:auto;flex-direction:row;align-items:center;gap:1rem;overflow-x:auto;padding:.6rem 1rem;border-right:0;border-bottom:1px solid var(--line)}.sd nav{flex-direction:row}.sd nav a{white-space:nowrap}.sd nav a.on::before{left:.6rem;right:.6rem;top:auto;bottom:0;width:auto;height:3px}.compose{flex-wrap:wrap}.compose .in{flex-basis:100%}}
`
