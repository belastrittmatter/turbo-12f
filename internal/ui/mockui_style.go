package ui

// One set of style primitives for every template, app or page. The scale is the factory's own (design/mock-templates.md):
// type 12 / 14 / 16 / 18 / 24 px, a display and a title size that follow the viewport, spacing .25 to 4.5rem, one radius.
// A template's stylesheet says `var(--s4)` and `var(--t-sm)`, never a size of its own; mockui_style_test.go fails when it does.

// baseCSS resets the page and carries what the viewer's comment mode draws on top of it.
const baseCSS = `*{box-sizing:border-box;margin:0;padding:0}
html{scroll-behavior:smooth}
body{background:var(--bg);color:var(--text);font-family:var(--font);font-size:var(--t-md);line-height:1.5;-webkit-font-smoothing:antialiased;overflow-x:hidden;min-height:100vh}
a{color:inherit;text-decoration:none}
button{font:inherit;cursor:pointer;border:0;color:inherit;background:none}
svg{display:block;max-width:100%}
a:focus-visible,button:focus-visible{outline:2px solid var(--primary);outline-offset:2px;border-radius:var(--r-sm)}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.row-toggle{cursor:pointer}
.row-toggle.on{outline:2px solid var(--primary);outline-offset:-2px}
html.t12-cm,html.t12-cm *{cursor:crosshair!important}
.t12-hl{outline:2px dashed #e11d48!important;outline-offset:2px;background-image:linear-gradient(rgba(225,29,72,.08),rgba(225,29,72,.08))}
#t12-pins{position:absolute;left:0;top:0;width:0;height:0;z-index:2147483000}
.t12-pin{position:absolute;width:28px;height:28px;margin:-14px 0 0 -14px;border-radius:50%;background:#e11d48;color:#fff;border:2px solid #fff;font:700 13px/24px ui-sans-serif,system-ui,sans-serif;text-align:center;box-shadow:0 4px 12px rgba(0,0,0,.4);cursor:pointer;pointer-events:auto}
.t12-pin.done{background:#64748b;opacity:.75}
.t12-pin.on{box-shadow:0 0 0 4px rgba(225,29,72,.35),0 4px 12px rgba(0,0,0,.4)}
.t12-pin.done.on{box-shadow:0 0 0 4px rgba(100,116,139,.4),0 4px 12px rgba(0,0,0,.4)}
`

// primitivesCSS is the shared vocabulary: scales, type, header, row, button, status, racing cues.
const primitivesCSS = `
:root{
--s1:.25rem;--s2:.5rem;--s3:.75rem;--s4:1rem;--s5:1.5rem;--s6:2rem;--s7:3rem;--s8:4.5rem;
--t-xs:.75rem;--t-sm:.875rem;--t-md:1rem;--t-lg:1.125rem;--t-xl:1.5rem;--t-title:clamp(1.75rem,1.25rem + 1.6vw,2.25rem);--t-display:clamp(2.25rem,1.4rem + 3.6vw,4rem);--t-numeral:clamp(2.75rem,1rem + 7vw,7rem);
--r:.625rem;--r-sm:.375rem;--r-phone:2.5rem;
--gutter:clamp(1rem,4vw,2.5rem);--measure:42rem;--wide:76rem;
--kerb:repeating-linear-gradient(-63.435deg,var(--primary) 0 6px,var(--p-soft) 6px 12px);
--kerb-bad:repeating-linear-gradient(-63.435deg,var(--bad) 0 6px,transparent 6px 12px);
--chq:conic-gradient(var(--chq-c) 25%,transparent 0 50%,var(--chq-c) 0 75%,transparent 0);
--mono:` + monoStack + `}
@keyframes kerb-run{to{background-position:0 26.833px}}
@media(prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important;scroll-behavior:auto!important}}
h1{font-size:var(--t-title);font-weight:600;line-height:1.1;letter-spacing:-.03em;text-wrap:balance}
h1.display{font-size:var(--t-display);line-height:1.05}
h2,h3{font-size:var(--t-md);font-weight:600;line-height:1.5;text-wrap:balance}
h2 .n{margin-left:var(--s2);color:var(--muted);font-weight:400;font-variant-numeric:tabular-nums}
.lbl{color:var(--muted);font-size:var(--t-sm);font-weight:500}
.eyb{color:var(--muted);font-size:var(--t-sm)}
.sub{max-width:48rem;margin-top:var(--s2);color:var(--muted);font-size:var(--t-sm)}
.lede{max-width:var(--measure);color:var(--muted);font-size:var(--t-lg)}
.num{font-family:var(--mono);font-variant-numeric:tabular-nums}
.ic{width:1rem;height:1rem;flex:none}
.btn{display:inline-flex;align-items:center;justify-content:center;gap:var(--s2);height:2rem;padding:0 var(--s3);border-radius:var(--r);background:var(--primary);color:var(--on-p);font-size:var(--t-sm);font-weight:500;white-space:nowrap}
.btn:hover{filter:brightness(1.08)}
.btn.lg{height:2.5rem;padding:0 var(--s4);font-size:var(--t-md)}
.btn.ghost{background:none;color:var(--text);box-shadow:inset 0 0 0 1px var(--line)}
.btn.ghost:hover{background:var(--field);filter:none}
.link{display:inline-flex;align-items:center;gap:var(--s2);color:var(--primary);font-weight:500}
.brand{display:inline-flex;align-items:center;gap:var(--s3);min-width:0;font-weight:600;letter-spacing:-.01em}
.brand i{display:grid;place-items:center;flex:none;width:1.75rem;height:1.75rem;border-radius:var(--r-sm);background:var(--primary);color:var(--on-p);font-size:var(--t-sm);font-style:normal;font-weight:700}
.brand span{white-space:nowrap}
.app{min-height:100vh;display:flex;flex-direction:column;background:var(--bg);color:var(--text);font-family:var(--font)}
.tb{position:sticky;top:0;z-index:5;display:flex;align-items:stretch;gap:var(--s6);height:3.5rem;padding:0 var(--gutter);overflow-x:auto;background:var(--bg);border-bottom:1px solid var(--line)}
.tb .brand{align-self:center;flex:none}
.tb nav{display:flex;flex:none;flex-wrap:nowrap;gap:var(--s1)}
.tb nav a{position:relative;flex:none;display:flex;align-items:center;padding:0 var(--s3);color:var(--muted);font-size:var(--t-sm);font-weight:500;white-space:nowrap}
.tb nav a:hover,.tb nav a.on{color:var(--text)}
.tb nav a.on::after{content:"";position:absolute;left:var(--s3);right:var(--s3);bottom:-1px;height:2px;background:var(--primary)}
.tbr{display:flex;flex:none;align-items:center;gap:var(--s4);margin-left:auto;color:var(--muted);font-size:var(--t-sm)}
.tbr b{color:var(--text);font-weight:500}
.mn{flex:1;padding:var(--s7) var(--gutter) var(--s8)}
.page{width:100%;max-width:var(--wide);margin:0 auto;display:flex;flex-direction:column;gap:var(--s6);container-type:inline-size}
.page.narrow{max-width:var(--measure)}
.ph{display:flex;flex-wrap:wrap;align-items:flex-end;justify-content:space-between;gap:var(--s4) var(--s6);padding-bottom:var(--s5);border-bottom:2px dashed var(--plum)}
.ph h1{margin-top:var(--s1)}
.hero{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s4);padding:var(--s6) 0 var(--s5)}
.hero h1{max-width:18ch;margin-top:var(--s1)}
.hero.split{display:grid;grid-template-columns:minmax(0,1.2fr) minmax(0,1fr);align-items:center;gap:var(--s7)}
.hero .hcol{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s4)}
@container (max-width:52rem){.hero.split{grid-template-columns:minmax(0,1fr);gap:var(--s5)}}
.acts-row{display:flex;flex-wrap:wrap;align-items:center;gap:var(--s5);margin-top:var(--s2)}
.rows{list-style:none;border-top:1px solid var(--line)}
.compose+.rows{border-top:0}
.row{position:relative;display:flex;align-items:flex-start;gap:var(--s4);padding:var(--s4) 0;border-bottom:1px solid var(--line)}
.rt{flex:1;min-width:0}
.rt b{display:block;font-weight:500}
.rt small{display:block;margin-top:2px;color:var(--muted);font-size:var(--t-sm)}
.meta{display:inline-flex;align-items:center;gap:var(--s2);max-width:45%;color:var(--muted);font-size:var(--t-sm);text-align:right;font-variant-numeric:tabular-nums}
.row>.meta{margin-left:auto}
.mk{display:grid;place-items:center;flex:none;width:1.125rem;height:1.125rem;margin-top:3px;border:1.5px solid var(--muted);border-radius:50%;color:var(--on-ok)}
.mk svg{width:.7rem;height:.7rem}
.s-done .mk{border-color:var(--ok);background:var(--ok)}
.s-done .rt b{color:var(--muted)}
.s-done .meta{color:var(--ok)}
.s-active .mk{border-color:var(--primary);background:radial-gradient(circle,var(--primary) 3px,transparent 3.5px)}
.s-now .mk{border-color:var(--primary)}
.s-bad .meta,.s-bad .mk{color:var(--bad);border-color:var(--bad)}
.flag{display:inline-block;width:.8rem;height:.8rem;border:1px solid var(--muted);background-image:conic-gradient(var(--text) 25%,transparent 0 50%,var(--text) 0 75%,transparent 0);background-size:6px 6px}
.row.s-now,.row.s-bad{padding-left:var(--s4)}
.row.s-now::before,.row.s-bad::before,.q.hot::before{content:"";position:absolute;background-image:var(--kerb);animation:kerb-run 1.1s linear infinite}
.row.s-now::before,.row.s-bad::before{left:0;top:var(--s3);bottom:var(--s3);width:3px}
.row.s-bad::before{background-image:var(--kerb-bad);animation-duration:.8s}
.bar{height:4px;margin-top:var(--s3);overflow:hidden;border-radius:2px;background:var(--field)}
.bar i{display:block;height:100%;border-radius:2px;background:linear-gradient(90deg,var(--p-soft),var(--primary))}
.bar i.over{background:var(--bad)}
.compose{display:flex;align-items:center;gap:var(--s3);padding-bottom:var(--s4);border-bottom:1px solid var(--line);color:var(--muted)}
.compose .in{flex:1;min-width:0}
`

// layoutsCSS composes the screens of an app, and of every page family whose screen is not its signature page.
const layoutsCSS = `
.cols{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr));gap:var(--s6)}
.col h3,.q h3{display:flex;align-items:baseline;justify-content:space-between;gap:var(--s3);padding-bottom:var(--s3);border-bottom:1px solid var(--line)}
.col .n{color:var(--muted);font-weight:400;font-variant-numeric:tabular-nums}
.col ul,.q ul{list-style:none}
.card{position:relative;padding:var(--s3) 0;border-bottom:1px solid var(--line)}
.card b{display:block;font-weight:500}.card small{display:block;color:var(--muted);font-size:var(--t-sm)}.card .meta{margin-top:var(--s1);max-width:none;text-align:left}
.matrix{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1px;overflow:hidden;border:1px solid var(--line);border-radius:var(--r);background:var(--line)}
.q{position:relative;min-height:15rem;padding:var(--s5);background:var(--bg)}
.q h3{flex-direction:column;gap:0;padding-bottom:var(--s2)}
.q h3 small{color:var(--muted);font-size:var(--t-sm);font-weight:400}
.q.hot::before{left:0;right:0;top:0;height:3px}
.q .card:last-child{border-bottom:0}
.cal{display:grid;grid-template-columns:3.5rem minmax(0,1fr)}
.hrs,.day{position:relative}
.hrs span{position:absolute;right:var(--s3);transform:translateY(-50%);color:var(--muted);font:500 var(--t-xs) var(--mono)}
.day{list-style:none;background-image:repeating-linear-gradient(to bottom,var(--line) 0 1px,transparent 1px var(--hh))}
.slot{position:absolute;display:flex;flex-direction:column;gap:2px;overflow:hidden;padding:var(--s2) var(--s3);border-radius:var(--r-sm);background:var(--field);box-shadow:inset 2px 0 0 var(--muted),inset 0 0 0 1px var(--line)}
.slot.short{justify-content:center;padding-top:2px;padding-bottom:2px}
.slot .sh{display:flex;align-items:baseline;justify-content:space-between;gap:var(--s3)}
.slot b{font-weight:500}.slot small{color:var(--muted);font-size:var(--t-sm)}
.slot .meta{flex:none}
.slot.s-now{box-shadow:inset 2px 0 0 var(--primary),inset 0 0 0 1px var(--line)}.slot.s-bad{box-shadow:inset 2px 0 0 var(--bad),inset 0 0 0 1px var(--line)}.slot.s-done{box-shadow:inset 2px 0 0 var(--ok),inset 0 0 0 1px var(--line)}
.agenda{list-style:none;border-top:1px solid var(--line)}
.agenda li{position:relative;display:grid;grid-template-columns:8rem minmax(0,1fr);gap:var(--s4);padding:var(--s4) 0;border-bottom:1px solid var(--line)}
.agenda time{color:var(--muted);font-size:var(--t-sm)}
.fin{display:grid;grid-template-columns:minmax(0,1fr);gap:var(--s6)}
.sum{display:flex;flex-wrap:wrap;align-items:baseline;gap:var(--s1) var(--s3);color:var(--muted)}
.sum b{color:var(--text);font:600 var(--t-title) var(--mono);font-variant-numeric:tabular-nums;letter-spacing:-.02em}
.sum .bar{flex-basis:100%}
.mtr .hd{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:var(--s1) var(--s4)}
.mtr .meta{max-width:none}
.form{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--s5)}
.fld.tall,.acts{grid-column:1/-1}
.fld .lbl{display:block;margin-bottom:var(--s2);color:var(--text)}
.inp{min-height:2.75rem;padding:var(--s3);border:1px solid var(--line);border-radius:var(--r);background:var(--field);color:var(--muted)}
.tall .inp{min-height:7rem}
.fld small{display:block;margin-top:var(--s2);color:var(--muted);font-size:var(--t-sm)}
.detail{display:grid;grid-template-columns:minmax(0,1fr);gap:var(--s7)}
.prose{max-width:var(--measure);font-size:var(--t-xl);line-height:1.5;letter-spacing:-.01em}
.thread h2{margin-bottom:var(--s3)}
.thread .compose{margin-top:var(--s4);padding:var(--s3) 0 0;border:0}
.av{display:grid;place-items:center;flex:none;width:2rem;height:2rem;border-radius:50%;background:var(--field);font-size:var(--t-sm);font-weight:600}
.set .meta,.val{color:var(--muted);font-size:var(--t-sm)}
.sw{position:relative;flex:none;width:2.5rem;height:1.5rem;border:1px solid var(--line);border-radius:999px}
.sw::after{content:"";position:absolute;top:3px;left:3px;width:1rem;height:1rem;border-radius:50%;background:var(--muted)}
.sw.on{border-color:var(--primary);background:var(--primary)}.sw.on::after{left:auto;right:3px;background:var(--on-p)}
.feat{padding:0 0 var(--s6);border-bottom:1px solid var(--line)}
.feat h2{margin:var(--s1) 0 var(--s2);max-width:36rem;font-size:var(--t-xl);font-weight:600;line-height:1.2;letter-spacing:-.02em}
.more{display:inline-flex;align-items:center;gap:var(--s2);margin-top:var(--s4);color:var(--primary);font-weight:500}
.posts{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,18rem),1fr));gap:0 var(--s7)}
.post{padding:var(--s5) 0;border-bottom:1px solid var(--line)}
.post h3{margin:var(--s1) 0}
.cartwrap{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);gap:var(--s7);align-items:start}
.cartwrap .row{align-items:center}
.cartwrap .price{font-size:var(--t-md);font-weight:500}
.cartwrap .per{color:var(--muted);font-size:var(--t-sm)}
.summary{display:flex;flex-direction:column;gap:var(--s4)}
.tot{display:flex;align-items:baseline;justify-content:space-between;padding-bottom:var(--s4);border-bottom:1px solid var(--line)}
.tot b{font-size:var(--t-xl);font-weight:600}
@container (min-width:56rem){.fin{grid-template-columns:minmax(16rem,1fr) 2fr;gap:var(--s8);align-items:start}.detail{grid-template-columns:minmax(0,3fr) minmax(0,2fr)}}
@container (max-width:44rem){.cartwrap{grid-template-columns:minmax(0,1fr);gap:var(--s5)}}
@container (max-width:36rem){.form,.matrix{grid-template-columns:minmax(0,1fr)}.agenda li{grid-template-columns:minmax(0,1fr);gap:var(--s1)}.q{min-height:0}}
`
