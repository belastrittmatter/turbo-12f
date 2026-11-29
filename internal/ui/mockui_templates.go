package ui

import (
	"fmt"
	"strings"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// template picks the layout family the factory chose; an unknown name draws the dashboard.
func (c *mockCtx) template() (css, body string) {
	switch c.spec.Template {
	case rolecontext.TemplateCountdown:
		return c.countdown()
	case rolecontext.TemplateLanding:
		return c.landing()
	case rolecontext.TemplateMobileApp:
		return c.mobileApp()
	case rolecontext.TemplateGame:
		return c.game()
	case rolecontext.TemplatePortfolio:
		return c.portfolio()
	case rolecontext.TemplateBlog:
		return c.blog()
	case rolecontext.TemplateEcommerce:
		return c.ecommerce()
	}
	return c.dashboard()
}

func (c *mockCtx) brandMark() string {
	r := []rune(c.spec.Brand)
	initial := "✦"
	if len(r) > 0 {
		initial = strings.ToUpper(string(r[0]))
	}
	return fmt.Sprintf(`<a class="brand" href="%s" data-screen="%s"><i>%s</i><span>%s</span></a>`, esc(c.screenURL(c.spec.Screens[0].ID)), esc(c.spec.Screens[0].ID), esc(initial), esc(c.spec.Brand))
}

func (c *mockCtx) cta(class string) string {
	if c.scr.Cta == "" {
		return ""
	}
	return fmt.Sprintf(`<button type="button" class="btn %s">%s</button>`, class, esc(c.scr.Cta))
}

func (c *mockCtx) eyebrow() string {
	if c.scr.Eyebrow == "" {
		return ""
	}
	return `<span class="pill">` + esc(c.scr.Eyebrow) + `</span>`
}

func (c *mockCtx) tagline(class string) string {
	if c.scr.Tagline == "" {
		return ""
	}
	return fmt.Sprintf(`<p class="%s">%s</p>`, class, esc(c.scr.Tagline))
}

func (c *mockCtx) footer() string {
	return fmt.Sprintf(`<footer class="foot" data-k="footer"><span>%s</span><span>© %d · %s</span></footer>`, esc(c.spec.Brand), c.now.Year(), esc(c.scr.Name))
}

func itemEmoji(it rolecontext.MockItem, i int) string {
	if it.Emoji != "" {
		return it.Emoji
	}
	return []string{"✨", "🎯", "🚀", "💡", "🎁", "🌟", "🔥", "🎨"}[i%8]
}

// --- countdown: a festive one-page event ---

func (c *mockCtx) countdown() (string, string) {
	target := time.Date(c.now.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
	if t, ok := rolecontext.ParseMockTarget(c.scr.Target); ok {
		target = t
	}
	left := max(0, int(target.Sub(c.now).Seconds()))
	tile := func(u string, v int, label string) string {
		return fmt.Sprintf(`<div class="tile"><b data-u="%s">%02d</b><small>%s</small></div>`, u, v, label)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<main class="cd" data-k="hero">%s<header class="cd-top">%s<nav>%s</nav></header><section class="cd-hero">%s<h1>%s</h1>%s`,
		c.decor(), c.brandMark(), c.nav(""), c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"))
	fmt.Fprintf(&b, `<div class="clock" data-k="clock" data-target="%s">%s%s%s%s</div><div class="cta-row">%s<button type="button" class="btn ghost">🎉 Share</button></div></section>`,
		target.Format("2006-01-02T15:04:05"), tile("d", left/86400, "days"), tile("h", left%86400/3600, "hours"), tile("m", left%3600/60, "minutes"), tile("s", left%60, "seconds"), c.cta(""))
	if len(c.scr.Items) > 0 {
		b.WriteString(`<section class="cd-items" data-k="highlights">`)
		for i, it := range c.scr.Items {
			fmt.Fprintf(&b, `<article class="card"><span class="em">%s</span><h3>%s</h3><p>%s</p>`, esc(itemEmoji(it, i)), esc(it.Title), esc(it.Text))
			if it.Meta != "" {
				fmt.Fprintf(&b, `<small>%s</small>`, esc(it.Meta))
			}
			b.WriteString(`</article>`)
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(c.footer() + `</main>`)
	return `
.cd{position:relative;min-height:100vh;overflow:hidden;display:flex;flex-direction:column;background:radial-gradient(1100px 620px at 50% -8%,var(--primary),transparent 70%),radial-gradient(800px 500px at 100% 100%,var(--secondary),transparent 65%),var(--bg)}
.cd>*{position:relative;z-index:1}.cd>.decor{position:absolute;z-index:0}
.cd-top{display:flex;justify-content:space-between;align-items:center;padding:1.4rem clamp(1rem,4vw,3rem)}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:800;font-size:1.1rem}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:.6rem;background:var(--grad);color:var(--on-primary);font-style:normal;font-weight:900}
.cd-top nav,.ln-top nav,.pf-top nav,.gm-top nav,.ec-top nav{display:flex;gap:.4rem;flex-wrap:wrap}
.cd-top nav a,.ln-top nav a,.pf-top nav a,.gm-top nav a,.ec-top nav a{padding:.35rem .9rem;border-radius:999px;font-size:.9rem;font-weight:600;opacity:.75}
.cd-top nav a.on,.ln-top nav a.on,.pf-top nav a.on,.gm-top nav a.on,.ec-top nav a.on{opacity:1;background:var(--glass);border:1px solid var(--line)}
.cd-hero{flex:1;display:flex;flex-direction:column;align-items:center;justify-content:center;text-align:center;gap:1.4rem;padding:2rem clamp(1rem,4vw,3rem) 3rem}
.cd-hero h1{font-size:clamp(2.6rem,9vw,7rem);line-height:.98;font-weight:900;letter-spacing:-.03em;max-width:15ch;background:linear-gradient(95deg,var(--accent),var(--text) 45%,var(--secondary));-webkit-background-clip:text;background-clip:text;color:transparent;filter:drop-shadow(0 6px 30px var(--primary))}
.sub{max-width:42rem;font-size:clamp(1rem,2.2vw,1.3rem);color:var(--muted)}
.clock{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:clamp(.5rem,2vw,1.4rem);width:min(100%,46rem);margin:.6rem 0}
.tile{padding:clamp(.8rem,3vw,1.8rem) .4rem;border-radius:1.4rem;background:var(--glass);border:1px solid var(--line);backdrop-filter:blur(10px);box-shadow:0 20px 50px -24px var(--primary),inset 0 1px 0 rgba(255,255,255,.18)}
.tile b{display:block;font-size:clamp(2rem,8vw,4.8rem);line-height:1;font-weight:900;font-variant-numeric:tabular-nums;color:var(--accent);text-shadow:0 0 28px var(--accent)}
.tile small{display:block;margin-top:.5rem;text-transform:uppercase;letter-spacing:.18em;font-size:.7rem;color:var(--muted)}
.cta-row{display:flex;gap:.8rem;flex-wrap:wrap;justify-content:center}
.cd-items{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:1rem;padding:0 clamp(1rem,4vw,3rem) 3rem;width:min(100%,72rem);margin:0 auto}
.card{padding:1.3rem;border-radius:1.2rem;background:var(--glass);border:1px solid var(--line);backdrop-filter:blur(8px)}
.card .em{font-size:2rem}.card h3{margin:.4rem 0 .2rem}.card p{color:var(--muted);font-size:.92rem}.card small{display:inline-block;margin-top:.7rem;color:var(--accent);font-weight:700}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
@media(max-width:560px){.clock{grid-template-columns:repeat(2,1fr)}}
`, b.String()
}

// --- landing: a marketing page ---

func (c *mockCtx) landing() (string, string) {
	th := c.th
	var b strings.Builder
	fmt.Fprintf(&b, `<header class="ln-top" data-k="nav">%s<nav>%s</nav>%s</header>`, c.brandMark(), c.nav(""), c.cta("sm"))
	fmt.Fprintf(&b, `<section class="ln-hero" data-k="hero">%s<div class="copy">%s<h1>%s</h1>%s<div class="cta-row">%s<button type="button" class="btn ghost">Watch demo ▶</button></div></div>`,
		c.decor(), c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"), c.cta(""))
	var bars strings.Builder
	for i := range 9 {
		hh := 30 + c.rnd.IntN(90)
		fmt.Fprintf(&bars, `<rect x="%d" y="%d" width="16" height="%d" rx="4" fill="%s" opacity="%.2f"/>`, 232+i*24, 262-hh, hh, []string{th.Primary, th.Secondary, th.Accent}[i%3], .55+float64(i%4)*.12)
	}
	fmt.Fprintf(&b, `<div class="shot" aria-hidden="true"><svg viewBox="0 0 480 320"><rect x="6" y="6" width="468" height="308" rx="22" fill="%s" stroke="%s" stroke-width="2"/><circle cx="30" cy="28" r="6" fill="#ff5f57"/><circle cx="50" cy="28" r="6" fill="#febc2e"/><circle cx="70" cy="28" r="6" fill="#28c840"/><rect x="28" y="56" width="150" height="14" rx="7" fill="%s"/><rect x="28" y="84" width="104" height="10" rx="5" fill="%s"/><rect x="28" y="106" width="78" height="64" rx="12" fill="%s"/><rect x="116" y="106" width="78" height="64" rx="12" fill="%s"/><rect x="204" y="106" width="78" height="64" rx="12" fill="%s"/><path d="M28 266 C70 210 110 250 150 214 S214 190 252 206" fill="none" stroke="%s" stroke-width="5" stroke-linecap="round"/>%s<rect x="320" y="56" width="130" height="14" rx="7" fill="%s" opacity=".6"/></svg></div></section>`,
		th.Surface, rgba(th.Text, .16), rgba(th.Text, .6), rgba(th.Text, .25), th.Primary, th.Secondary, th.Accent, th.Accent, bars.String(), rgba(th.Text, .5))
	if len(c.scr.Items) > 0 {
		fmt.Fprintf(&b, `<section class="ln-feats" data-k="features"><h2>%s</h2><div class="grid">`, esc(c.scr.Name))
		for i, it := range c.scr.Items {
			fmt.Fprintf(&b, `<article class="feat"><span class="em" style="background:linear-gradient(135deg,%s,%s)">%s</span><h3>%s</h3><p>%s</p>`, c.palette()[i%3], c.palette()[(i+1)%3], esc(itemEmoji(it, i)), esc(it.Title), esc(it.Text))
			if it.Meta != "" {
				fmt.Fprintf(&b, `<small>%s</small>`, esc(it.Meta))
			}
			b.WriteString(`</article>`)
		}
		b.WriteString(`</div></section>`)
	}
	fmt.Fprintf(&b, `<section class="ln-band" data-k="cta"><h2>%s</h2>%s</section>`, esc(c.scr.Headline), c.cta("light"))
	b.WriteString(c.footer())
	return `
.ln-top{position:relative;z-index:2;display:flex;align-items:center;justify-content:space-between;gap:1rem;padding:1.1rem clamp(1rem,4vw,3rem);flex-wrap:wrap}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:800;font-size:1.1rem}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:.6rem;background:var(--grad);color:var(--on-primary);font-style:normal;font-weight:900}
.btn.sm{padding:.5rem 1.1rem;font-size:.9rem}
.ln-hero{position:relative;overflow:hidden;display:grid;grid-template-columns:1.05fr 1fr;gap:2rem;align-items:center;padding:3rem clamp(1rem,4vw,3rem) 4.5rem;background:radial-gradient(900px 500px at 15% 0,` + rgba(c.th.Primary, .35) + `,transparent 70%)}
.ln-hero>*{position:relative;z-index:1}.ln-hero>.decor{position:absolute;z-index:0;opacity:.55}
.copy{display:flex;flex-direction:column;gap:1.2rem;align-items:flex-start}
.copy h1{font-size:clamp(2.2rem,5.6vw,4.4rem);line-height:1.04;font-weight:900;letter-spacing:-.03em}
.sub{font-size:1.15rem;color:var(--muted);max-width:34rem}
.cta-row{display:flex;gap:.8rem;flex-wrap:wrap}
.shot svg{width:100%;filter:drop-shadow(0 40px 50px ` + rgba(c.th.Primary, .45) + `);transform:perspective(1200px) rotateY(-9deg) rotateX(3deg)}
.ln-feats{padding:4rem clamp(1rem,4vw,3rem);max-width:78rem;margin:0 auto}
.ln-feats h2{font-size:clamp(1.6rem,3.4vw,2.4rem);margin-bottom:1.6rem;letter-spacing:-.02em}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:1.1rem}
.feat{padding:1.5rem;border-radius:1.3rem;background:var(--surface);border:1px solid var(--line);box-shadow:0 20px 40px -28px var(--primary)}
.feat .em{display:grid;place-items:center;width:3rem;height:3rem;border-radius:1rem;font-size:1.5rem;margin-bottom:.9rem}
.feat h3{margin-bottom:.3rem}.feat p{color:var(--muted);font-size:.95rem}.feat small{display:inline-block;margin-top:.8rem;font-weight:700;color:var(--accent)}
.ln-band{margin:1rem clamp(1rem,4vw,3rem) 3.5rem;padding:clamp(2rem,6vw,4rem);border-radius:2rem;text-align:center;background:var(--grad);color:var(--on-primary);display:flex;flex-direction:column;align-items:center;gap:1.4rem}
.ln-band h2{font-size:clamp(1.6rem,4vw,2.8rem);max-width:22ch;letter-spacing:-.02em}
.btn.light{background:#fff;color:#0b0b12;box-shadow:none}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
@media(max-width:820px){.ln-hero{grid-template-columns:1fr}.shot{order:-1}}
`, b.String()
}

// --- mobile app: a phone with a tab bar ---

func (c *mockCtx) mobileApp() (string, string) {
	var b strings.Builder
	glyphs := []string{"◉", "▦", "✚", "☰", "★", "⚙"}
	fmt.Fprintf(&b, `<div class="stage">%s<div class="phone" data-k="phone"><div class="notch"></div><div class="status"><b>9:41</b><span>▂▄▆ 5G ▮</span></div><div class="scr"><header class="greet">%s<h1>%s</h1></header><div class="hero-card" data-k="hero">%s<div class="orb"></div>%s</div>`,
		c.decor(), c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"), c.cta(""))
	if len(c.scr.Items) > 0 {
		fmt.Fprintf(&b, `<h2>%s</h2><ul class="list" data-k="list">`, esc(c.scr.Name))
		for i, it := range c.scr.Items {
			fmt.Fprintf(&b, `<li class="row-toggle"><span class="av" style="background:linear-gradient(135deg,%s,%s)">%s</span><div><b>%s</b><small>%s</small></div>`,
				c.palette()[i%3], c.palette()[(i+1)%3], esc(itemEmoji(it, i)), esc(it.Title), esc(it.Text))
			if it.Meta != "" {
				fmt.Fprintf(&b, `<em>%s</em>`, esc(it.Meta))
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</div><nav class="tabbar" data-k="tabs">`)
	for i, s := range c.spec.Screens {
		cls := ""
		if i == c.idx {
			cls = ` class="on"`
		}
		fmt.Fprintf(&b, `<a%s href="%s" data-screen="%s"><i>%s</i><span>%s</span></a>`, cls, esc(c.screenURL(s.ID)), esc(s.ID), glyphs[i%len(glyphs)], esc(s.Name))
	}
	b.WriteString(`</nav></div></div>`)
	return `
.stage{position:relative;min-height:100vh;display:grid;place-items:center;padding:2.5rem 1rem;overflow:hidden;background:radial-gradient(800px 600px at 20% 10%,var(--primary),transparent 65%),radial-gradient(700px 600px at 90% 90%,var(--secondary),transparent 60%),var(--bg)}
.stage>.decor{opacity:.5}
.phone{position:relative;z-index:1;width:min(100%,390px);min-height:780px;border-radius:46px;border:10px solid #0b0b12;background:var(--bg);box-shadow:0 50px 80px -30px rgba(0,0,0,.6),0 0 0 2px rgba(255,255,255,.12);display:flex;flex-direction:column;overflow:hidden}
.notch{position:absolute;top:0;left:50%;width:128px;height:26px;margin-left:-64px;background:#0b0b12;border-radius:0 0 18px 18px;z-index:3}
.status{display:flex;justify-content:space-between;padding:.7rem 1.6rem .2rem;font-size:.8rem;font-weight:700}
.scr{flex:1;padding:.6rem 1.2rem 1.2rem;display:flex;flex-direction:column;gap:1rem}
.greet{display:flex;flex-direction:column;gap:.5rem;align-items:flex-start;padding-top:.5rem}
.greet h1{font-size:1.9rem;line-height:1.1;letter-spacing:-.02em;font-weight:800}
.hero-card{position:relative;overflow:hidden;padding:1.3rem;border-radius:1.6rem;background:var(--grad);color:var(--on-primary);display:flex;flex-direction:column;gap:.9rem;align-items:flex-start;box-shadow:0 20px 40px -22px var(--primary)}
.hero-card .sub{max-width:80%;font-size:.95rem;color:inherit;opacity:.92}
.hero-card .orb{position:absolute;right:-30px;top:-30px;width:130px;height:130px;border-radius:50%;background:rgba(255,255,255,.22)}
.hero-card .btn{background:#fff;color:#0b0b12;padding:.6rem 1.2rem;box-shadow:none}
.scr h2{font-size:1.05rem;font-weight:800}
.list{list-style:none;display:flex;flex-direction:column;gap:.6rem}
.list li{display:flex;align-items:center;gap:.8rem;padding:.7rem;border-radius:1.1rem;background:var(--surface);border:1px solid var(--line)}
.list .av{display:grid;place-items:center;width:2.8rem;height:2.8rem;border-radius:.9rem;font-size:1.35rem;flex:none}
.list div{flex:1;min-width:0}.list b{display:block;font-size:.95rem}.list small{color:var(--muted);font-size:.8rem}
.list em{font-style:normal;font-weight:800;font-size:.8rem;padding:.2rem .6rem;border-radius:999px;background:var(--glass);color:var(--accent)}
.tabbar{position:sticky;bottom:0;display:flex;justify-content:space-around;padding:.6rem .4rem .9rem;background:var(--surface);border-top:1px solid var(--line)}
.tabbar a{display:flex;flex-direction:column;align-items:center;gap:.1rem;font-size:.68rem;font-weight:600;color:var(--muted);min-width:3.4rem}
.tabbar i{font-style:normal;font-size:1.2rem}
.tabbar a.on{color:var(--primary)}
.tabbar a.on i{display:grid;place-items:center;width:2.2rem;height:2.2rem;border-radius:50%;background:var(--grad);color:var(--on-primary);margin-top:-.4rem;box-shadow:0 8px 16px -8px var(--primary)}
@media(max-width:480px){.stage{padding:0;display:block}.phone{width:100%;min-height:100vh;border:0;border-radius:0;box-shadow:none}.notch{display:none}}
`, b.String()
}

// --- game: a board you can play ---

func (c *mockCtx) game() (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, `<main class="gm" data-game>%s<header class="gm-top">%s<nav>%s</nav></header><section class="gm-main"><div class="hud" data-k="hud"><div>Score<b data-score>0</b></div><div>Time<b data-time>20</b></div><div>Level<b>1</b></div></div>%s<h1>%s</h1>%s<div class="board" data-k="board">`,
		c.decor(), c.brandMark(), c.nav(""), c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"))
	items := c.scr.Items
	for i := range 16 {
		face := "★"
		if len(items) > 0 {
			face = itemEmoji(items[i%len(items)], i)
		}
		fmt.Fprintf(&b, `<button type="button" class="cell" aria-label="Cell %d"><span>%s</span></button>`, i+1, esc(face))
	}
	label := c.scr.Cta
	if label == "" {
		label = "Start"
	}
	fmt.Fprintf(&b, `</div><button type="button" class="btn" data-start>%s</button></section>`, esc(label))
	if len(items) > 0 {
		fmt.Fprintf(&b, `<section class="levels" data-k="levels"><h2>%s</h2><div class="lv">`, esc(c.scr.Name))
		for i, it := range items {
			fmt.Fprintf(&b, `<article class="card row-toggle"><span class="em">%s</span><div><b>%s</b><small>%s</small></div><em>%s</em></article>`, esc(itemEmoji(it, i)), esc(it.Title), esc(it.Text), esc(it.Meta))
		}
		b.WriteString(`</div></section>`)
	}
	b.WriteString(c.footer() + `</main>`)
	return `
.gm{position:relative;min-height:100vh;overflow:hidden;background:radial-gradient(900px 600px at 50% 0,var(--primary),transparent 70%),var(--bg)}
.gm>*{position:relative;z-index:1}.gm>.decor{position:absolute;z-index:0}
.gm-top{display:flex;justify-content:space-between;align-items:center;padding:1.2rem clamp(1rem,4vw,3rem);flex-wrap:wrap;gap:.6rem}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:900;font-size:1.15rem;letter-spacing:.04em;text-transform:uppercase}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:.6rem;background:var(--grad);color:var(--on-primary);font-style:normal}
.gm-main{display:flex;flex-direction:column;align-items:center;text-align:center;gap:1rem;padding:1rem clamp(1rem,4vw,3rem) 2rem}
.hud{display:flex;gap:.8rem}.hud div{min-width:5.2rem;padding:.5rem 1rem;border-radius:1rem;background:var(--glass);border:1px solid var(--line);font-size:.7rem;letter-spacing:.14em;text-transform:uppercase;color:var(--muted)}
.hud b{display:block;font-size:1.7rem;letter-spacing:0;color:var(--accent);font-variant-numeric:tabular-nums}
.gm-main h1{font-size:clamp(2.2rem,6vw,4.6rem);line-height:1;font-weight:900;letter-spacing:-.02em;text-transform:uppercase;background:linear-gradient(90deg,var(--accent),var(--secondary));-webkit-background-clip:text;background-clip:text;color:transparent}
.sub{color:var(--muted);max-width:36rem}
.board{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:.7rem;width:min(100%,26rem);padding:.9rem;border-radius:1.6rem;background:var(--surface);border:2px solid var(--line);box-shadow:0 30px 60px -30px var(--primary)}
.cell{aspect-ratio:1;border-radius:1rem;background:var(--glass);border:1px solid var(--line);font-size:clamp(1.4rem,6vw,2.2rem);display:grid;place-items:center;transition:transform .12s,background .12s}
.cell span{opacity:.18;transition:opacity .12s}
.cell.lit{background:var(--grad);transform:scale(1.06);box-shadow:0 0 28px var(--primary)}.cell.lit span{opacity:1}
.levels{padding:1rem clamp(1rem,4vw,3rem) 3rem;max-width:64rem;margin:0 auto}.levels h2{margin-bottom:1rem}
.lv{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:.8rem}
.card{display:flex;align-items:center;gap:.8rem;padding:.9rem 1rem;border-radius:1.1rem;background:var(--surface);border:1px solid var(--line);text-align:left}
.card .em{font-size:1.8rem}.card div{flex:1}.card b{display:block}.card small{color:var(--muted)}
.card em{font-style:normal;font-weight:800;color:var(--accent)}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
.gm-top nav{display:flex;gap:.4rem;flex-wrap:wrap}
`, b.String()
}

// --- portfolio: a person's or studio's work ---

func (c *mockCtx) portfolio() (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, `<header class="pf-top">%s<nav>%s</nav></header><section class="pf-hero" data-k="hero">%s<div>%s<h1>%s</h1>%s<div class="cta-row">%s<button type="button" class="btn ghost">Say hello ✉</button></div></div></section>`,
		c.brandMark(), c.nav(""), c.decor(), c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"), c.cta(""))
	if len(c.scr.Items) > 0 {
		fmt.Fprintf(&b, `<section class="pf-work" data-k="work"><h2>%s</h2><div class="masonry">`, esc(c.scr.Name))
		for i, it := range c.scr.Items {
			fmt.Fprintf(&b, `<article class="work">%s<div class="cap"><h3>%s</h3><p>%s</p>`, c.cover(i, itemEmoji(it, i), "art"), esc(it.Title), esc(it.Text))
			if it.Meta != "" {
				fmt.Fprintf(&b, `<small>%s</small>`, esc(it.Meta))
			}
			b.WriteString(`</div></article>`)
		}
		b.WriteString(`</div></section>`)
	}
	b.WriteString(c.footer())
	return `
.pf-top{position:relative;z-index:2;display:flex;justify-content:space-between;align-items:center;gap:1rem;padding:1.2rem clamp(1rem,4vw,3rem);flex-wrap:wrap}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:800;font-size:1.1rem}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:50%;background:var(--grad);color:var(--on-primary);font-style:normal;font-weight:900}
.pf-hero{position:relative;overflow:hidden;padding:clamp(3rem,10vw,7rem) clamp(1rem,4vw,3rem);min-height:62vh;display:flex;align-items:center}
.pf-hero>div{position:relative;z-index:1;display:flex;flex-direction:column;gap:1.3rem;align-items:flex-start;max-width:56rem}
.pf-hero h1{font-size:clamp(2.8rem,9vw,7.2rem);line-height:.95;font-weight:900;letter-spacing:-.04em}
.pf-hero h1::first-line{background:var(--grad);-webkit-background-clip:text;background-clip:text;color:transparent}
.sub{font-size:clamp(1.05rem,2.2vw,1.4rem);color:var(--muted);max-width:38rem}
.cta-row{display:flex;gap:.8rem;flex-wrap:wrap}
.pf-work{padding:1rem clamp(1rem,4vw,3rem) 4rem}.pf-work h2{font-size:clamp(1.5rem,3vw,2.2rem);margin-bottom:1.4rem;letter-spacing:-.02em}
.masonry{display:grid;grid-template-columns:repeat(auto-fill,minmax(250px,1fr));grid-auto-rows:150px;gap:1.1rem}
.work{display:flex;flex-direction:column;border-radius:1.4rem;overflow:hidden;background:var(--surface);border:1px solid var(--line);grid-row:span 3;transition:transform .2s}
.work:nth-child(3n+1){grid-row:span 4}.work:hover{transform:translateY(-4px)}
.work .art{flex:1;min-height:150px}.work .art span{font-size:3.6rem}
.cap{padding:1rem 1.1rem 1.2rem}.cap h3{font-size:1.1rem}.cap p{color:var(--muted);font-size:.9rem;margin-top:.2rem}.cap small{display:inline-block;margin-top:.6rem;font-weight:700;color:var(--accent)}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
.pf-top nav{display:flex;gap:.4rem;flex-wrap:wrap}
`, b.String()
}

// --- blog: articles to read ---

func (c *mockCtx) blog() (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, `<header class="bl-mast" data-k="masthead"><small>%s</small><a class="title" href="%s" data-screen="%s">%s</a><nav>%s</nav></header>`,
		esc(c.scr.Eyebrow), esc(c.screenURL(c.spec.Screens[0].ID)), esc(c.spec.Screens[0].ID), esc(c.spec.Brand), c.nav(""))
	fmt.Fprintf(&b, `<section class="bl-intro" data-k="intro">%s<h1>%s</h1>%s</section>`, c.decor(), esc(c.scr.Headline), c.tagline("sub"))
	items := c.scr.Items
	if len(items) > 0 {
		f := items[0]
		fmt.Fprintf(&b, `<article class="feature" data-k="featured">%s<div><span class="pill">%s</span><h2>%s</h2><p>%s</p><a class="more">Read the story →</a></div></article>`,
			c.cover(0, itemEmoji(f, 0), "big"), esc(cmpStr(f.Meta, "Featured")), esc(f.Title), esc(f.Text))
	}
	if len(items) > 1 {
		b.WriteString(`<section class="posts" data-k="posts">`)
		for i, it := range items[1:] {
			fmt.Fprintf(&b, `<article class="post">%s<small>%s</small><h3>%s</h3><p>%s</p><a class="more">Read →</a></article>`, c.cover(i+1, itemEmoji(it, i+1), "thumb"), esc(it.Meta), esc(it.Title), esc(it.Text))
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(c.footer())
	return `
.bl-mast{display:flex;flex-direction:column;align-items:center;gap:.5rem;padding:1.6rem 1rem 1rem;border-bottom:3px double var(--line)}
.bl-mast small{text-transform:uppercase;letter-spacing:.3em;font-size:.7rem;color:var(--muted)}
.bl-mast .title{font-size:clamp(2rem,6vw,3.6rem);font-weight:900;letter-spacing:-.02em;font-family:var(--font);background:var(--grad);-webkit-background-clip:text;background-clip:text;color:transparent}
.bl-mast nav{display:flex;gap:1.2rem;flex-wrap:wrap;justify-content:center}.bl-mast nav a{font-weight:600;font-size:.95rem;color:var(--muted);padding-bottom:.2rem;border-bottom:2px solid transparent}
.bl-mast nav a.on{color:var(--text);border-color:var(--accent)}
.bl-intro{position:relative;overflow:hidden;text-align:center;padding:clamp(2rem,6vw,4rem) 1rem;display:flex;flex-direction:column;gap:.8rem;align-items:center}
.bl-intro>*{position:relative;z-index:1}.bl-intro>.decor{position:absolute;z-index:0;opacity:.35}
.bl-intro h1{font-size:clamp(1.9rem,5vw,3.4rem);line-height:1.1;max-width:20ch;letter-spacing:-.02em}
.sub{color:var(--muted);max-width:38rem;font-size:1.1rem}
.feature{display:grid;grid-template-columns:1.2fr 1fr;gap:clamp(1rem,3vw,2.2rem);align-items:center;margin:0 auto;padding:0 clamp(1rem,4vw,3rem) 2.5rem;max-width:74rem}
.feature .big{aspect-ratio:16/10;border-radius:1.4rem}.feature .big span{font-size:5rem}
.feature h2{font-size:clamp(1.5rem,3vw,2.2rem);line-height:1.15;margin:.7rem 0}.feature p{color:var(--muted);font-size:1.05rem}
.more{display:inline-block;margin-top:.9rem;font-weight:700;color:var(--primary);cursor:pointer}
.posts{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:1.5rem;padding:0 clamp(1rem,4vw,3rem) 3rem;max-width:74rem;margin:0 auto}
.post .thumb{aspect-ratio:4/3;border-radius:1.1rem;margin-bottom:.8rem}.post small{display:block;color:var(--accent);font-weight:700;font-size:.78rem;text-transform:uppercase;letter-spacing:.1em}
.post h3{font-size:1.2rem;margin:.2rem 0}.post p{color:var(--muted);font-size:.93rem}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
@media(max-width:760px){.feature{grid-template-columns:1fr}}
`, b.String()
}

func cmpStr(a, fallback string) string {
	if a != "" {
		return a
	}
	return fallback
}

// --- ecommerce: a shop front ---

func (c *mockCtx) ecommerce() (string, string) {
	var b strings.Builder
	if c.scr.Eyebrow != "" {
		fmt.Fprintf(&b, `<div class="promo" data-k="promo">%s</div>`, esc(c.scr.Eyebrow))
	}
	fmt.Fprintf(&b, `<header class="ec-top" data-k="nav">%s<nav>%s</nav><div class="tools"><span class="search">🔍 Search</span><span class="cart">🛒 <b data-cart>0</b></span></div></header>`, c.brandMark(), c.nav(""))
	items := c.scr.Items
	fmt.Fprintf(&b, `<section class="ec-hero" data-k="hero">%s<div class="copy"><h1>%s</h1>%s%s</div><div class="stack" aria-hidden="true">`, c.decor(), esc(c.scr.Headline), c.tagline("sub"), c.cta(""))
	for i := range 3 {
		emoji := ""
		if len(items) > 0 {
			emoji = itemEmoji(items[i%len(items)], i)
		}
		b.WriteString(c.cover(i+2, emoji, fmt.Sprintf("hero-%d", i)))
	}
	b.WriteString(`</div></section>`)
	if len(items) > 0 {
		fmt.Fprintf(&b, `<section class="ec-grid" data-k="products"><h2>%s</h2><div class="products">`, esc(c.scr.Name))
		for i, it := range items {
			fmt.Fprintf(&b, `<article class="product">%s<h3>%s</h3><p>%s</p><div class="buy"><b>%s</b><button type="button" class="btn sm" data-add>Add to cart</button></div></article>`,
				c.cover(i, itemEmoji(it, i), "photo"), esc(it.Title), esc(it.Text), esc(it.Meta))
		}
		b.WriteString(`</div></section>`)
	}
	b.WriteString(c.footer())
	return `
.promo{padding:.55rem 1rem;text-align:center;background:var(--grad);color:var(--on-primary);font-weight:700;font-size:.85rem;letter-spacing:.06em}
.ec-top{display:flex;align-items:center;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1rem clamp(1rem,4vw,3rem);border-bottom:1px solid var(--line);background:var(--surface)}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:900;font-size:1.2rem}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:.6rem;background:var(--grad);color:var(--on-primary);font-style:normal}
.tools{display:flex;gap:.6rem;align-items:center}.search,.cart{padding:.4rem .9rem;border-radius:999px;background:var(--glass);border:1px solid var(--line);font-size:.85rem}.cart b{color:var(--accent)}
.btn.sm{padding:.45rem 1rem;font-size:.82rem}
.ec-hero{position:relative;overflow:hidden;display:grid;grid-template-columns:1.1fr 1fr;gap:2rem;align-items:center;padding:3rem clamp(1rem,4vw,3rem);background:linear-gradient(120deg,` + rgba(c.th.Primary, .22) + `,` + rgba(c.th.Secondary, .22) + `)}
.ec-hero>*{position:relative;z-index:1}.ec-hero>.decor{position:absolute;z-index:0;opacity:.5}
.copy{display:flex;flex-direction:column;gap:1.1rem;align-items:flex-start}.copy h1{font-size:clamp(2.1rem,5vw,4rem);line-height:1.04;font-weight:900;letter-spacing:-.03em}
.sub{color:var(--muted);font-size:1.1rem;max-width:30rem}
.stack{position:relative;height:300px}.stack .cover{position:absolute;width:48%;aspect-ratio:3/4;border-radius:1.4rem;box-shadow:0 30px 50px -24px rgba(0,0,0,.5);border:4px solid var(--surface)}
.hero-0{left:2%;top:14%;transform:rotate(-8deg)}.hero-1{left:26%;top:0;transform:rotate(2deg);z-index:2}.hero-2{right:0;top:18%;transform:rotate(9deg)}
.ec-grid{padding:2.5rem clamp(1rem,4vw,3rem) 3.5rem;max-width:80rem;margin:0 auto}.ec-grid h2{margin-bottom:1.3rem;font-size:1.6rem;letter-spacing:-.02em}
.products{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:1.2rem}
.product{padding:.8rem;border-radius:1.3rem;background:var(--surface);border:1px solid var(--line);display:flex;flex-direction:column;gap:.3rem;transition:transform .2s}.product:hover{transform:translateY(-4px)}
.photo{aspect-ratio:1;border-radius:1rem;margin-bottom:.5rem}.photo span{font-size:3.4rem}
.product h3{font-size:1rem;padding:0 .3rem}.product p{color:var(--muted);font-size:.85rem;padding:0 .3rem}
.buy{display:flex;justify-content:space-between;align-items:center;padding:.5rem .3rem .2rem;margin-top:auto}.buy b{font-size:1.15rem}
.foot{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap;padding:1.2rem clamp(1rem,4vw,3rem);border-top:1px solid var(--line);color:var(--muted);font-size:.85rem}
.ec-top nav{display:flex;gap:.4rem;flex-wrap:wrap}.ec-top nav a{padding:.35rem .9rem;border-radius:999px;font-size:.9rem;font-weight:600;opacity:.75}.ec-top nav a.on{opacity:1;background:var(--glass);border:1px solid var(--line)}
@media(max-width:820px){.ec-hero{grid-template-columns:1fr}.stack{height:240px}}
`, b.String()
}

// --- dashboard: a tool used every day ---

func (c *mockCtx) dashboard() (string, string) {
	th := c.th
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="db"><aside class="side" data-k="sidebar">%s<nav>`, c.brandMark())
	for i, s := range c.spec.Screens {
		cls := ""
		if i == c.idx {
			cls = ` class="on"`
		}
		fmt.Fprintf(&b, `<a%s href="%s" data-screen="%s"><i>%s</i>%s</a>`, cls, esc(c.screenURL(s.ID)), esc(s.ID), []string{"▤", "◔", "☷", "⚑", "✉", "⚙"}[i%6], esc(s.Name))
	}
	fmt.Fprintf(&b, `</nav></aside><main class="main"><header class="bar" data-k="topbar"><b>%s</b><span class="search">🔍 Search</span><span class="me">%s</span></header>`, esc(c.scr.Name), esc(strings.ToUpper(string([]rune(c.spec.Brand + "?")[:1]))))
	fmt.Fprintf(&b, `<section class="intro" data-k="intro">%s<h1>%s</h1>%s%s</section>`, c.eyebrow(), esc(c.scr.Headline), c.tagline("sub"), c.cta("sm"))
	items := c.scr.Items
	kpis := items[:min(4, len(items))]
	if len(kpis) > 0 {
		b.WriteString(`<section class="kpis" data-k="kpis">`)
		for i, it := range kpis {
			fmt.Fprintf(&b, `<article class="kpi"><span class="dot" style="background:%s"></span><small>%s</small><b>%s</b><p>%s</p></article>`, c.palette()[i%3], esc(it.Title), esc(cmpStr(it.Meta, itemEmoji(it, i))), esc(it.Text))
		}
		b.WriteString(`</section>`)
	}
	// chart
	pts := make([]float64, 12)
	v := 120.0
	for i := range pts {
		v = max(30, min(170, v+float64(c.rnd.IntN(60))-26))
		pts[i] = v
	}
	var line, area strings.Builder
	for i, p := range pts {
		x := 10 + float64(i)*(580.0/11)
		if i == 0 {
			fmt.Fprintf(&line, "M%.0f %.0f", x, 190-p)
		} else {
			fmt.Fprintf(&line, " L%.0f %.0f", x, 190-p)
		}
	}
	fmt.Fprintf(&area, "%s L590 190 L10 190 Z", line.String())
	var bars strings.Builder
	for i := range 12 {
		hh := 20 + c.rnd.IntN(60)
		fmt.Fprintf(&bars, `<rect x="%d" y="%d" width="22" height="%d" rx="5" fill="%s" opacity=".35"/>`, 4+i*52, 190-hh, hh, th.Secondary)
	}
	fmt.Fprintf(&b, `<section class="panels"><article class="panel chart" data-k="chart"><h3>Overview</h3><svg viewBox="0 0 600 200" preserveAspectRatio="none"><defs><linearGradient id="ar" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="%s" stop-opacity=".45"/><stop offset="1" stop-color="%s" stop-opacity="0"/></linearGradient></defs>%s<path d="%s" fill="url(#ar)"/><path d="%s" fill="none" stroke="%s" stroke-width="3.5" stroke-linejoin="round"/></svg></article>`,
		th.Primary, th.Primary, bars.String(), area.String(), line.String(), th.Primary)
	rest := items
	if len(items) > 4 {
		rest = items[4:]
	} else {
		rest = nil
	}
	if len(rest) > 0 || len(items) > 0 {
		list := rest
		if len(list) == 0 {
			list = items
		}
		b.WriteString(`<article class="panel list" data-k="list"><h3>Recent</h3><ul>`)
		for i, it := range list {
			fmt.Fprintf(&b, `<li class="row-toggle"><span class="av" style="background:%s">%s</span><div><b>%s</b><small>%s</small></div><em>%s</em></li>`, c.palette()[i%3], esc(itemEmoji(it, i)), esc(it.Title), esc(it.Text), esc(it.Meta))
		}
		b.WriteString(`</ul></article>`)
	}
	b.WriteString(`</section></main></div>`)
	return `
.db{display:grid;grid-template-columns:230px 1fr;min-height:100vh}
.side{padding:1.2rem .9rem;background:var(--surface);border-right:1px solid var(--line);display:flex;flex-direction:column;gap:1.4rem}
.brand{display:inline-flex;align-items:center;gap:.6rem;font-weight:800;padding:0 .4rem}
.brand i{display:grid;place-items:center;width:2rem;height:2rem;border-radius:.6rem;background:var(--grad);color:var(--on-primary);font-style:normal;font-weight:900}
.side nav{display:flex;flex-direction:column;gap:.2rem}.side nav a{display:flex;align-items:center;gap:.7rem;padding:.55rem .7rem;border-radius:.7rem;font-weight:600;font-size:.92rem;color:var(--muted)}
.side nav a i{font-style:normal;width:1.2rem;text-align:center}.side nav a.on{background:var(--glass);color:var(--text);box-shadow:inset 3px 0 0 var(--primary)}
.main{padding:1rem clamp(1rem,3vw,2rem) 2rem;display:flex;flex-direction:column;gap:1.2rem;min-width:0}
.bar{display:flex;align-items:center;gap:1rem}.bar b{font-size:1.05rem}.search{margin-left:auto;padding:.4rem .9rem;border-radius:.7rem;background:var(--glass);border:1px solid var(--line);font-size:.85rem;color:var(--muted)}
.me{display:grid;place-items:center;width:2.1rem;height:2.1rem;border-radius:50%;background:var(--grad);color:var(--on-primary);font-weight:800}
.intro{display:flex;flex-direction:column;gap:.5rem;align-items:flex-start}.intro h1{font-size:clamp(1.5rem,3vw,2.2rem);letter-spacing:-.02em;line-height:1.15}.sub{color:var(--muted);max-width:44rem}
.btn.sm{padding:.5rem 1.1rem;font-size:.88rem;border-radius:.7rem}
.kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:1rem}
.kpi{position:relative;padding:1.1rem 1.2rem;border-radius:1.1rem;background:var(--surface);border:1px solid var(--line)}
.kpi .dot{position:absolute;top:1.1rem;right:1.2rem;width:.7rem;height:.7rem;border-radius:50%}.kpi small{color:var(--muted);font-weight:600}.kpi b{display:block;font-size:1.9rem;letter-spacing:-.02em;margin:.2rem 0}.kpi p{font-size:.8rem;color:var(--muted)}
.panels{display:grid;grid-template-columns:1.6fr 1fr;gap:1rem}
.panel{padding:1.2rem;border-radius:1.1rem;background:var(--surface);border:1px solid var(--line);min-width:0}.panel h3{font-size:.95rem;margin-bottom:.8rem}
.chart svg{width:100%;height:210px}
.list ul{list-style:none;display:flex;flex-direction:column;gap:.5rem}.list li{display:flex;align-items:center;gap:.7rem;padding:.4rem;border-radius:.8rem}
.list .av{display:grid;place-items:center;width:2.2rem;height:2.2rem;border-radius:.7rem;font-size:1.1rem;flex:none}.list div{flex:1;min-width:0}.list b{display:block;font-size:.9rem}.list small{color:var(--muted);font-size:.78rem}
.list em{font-style:normal;font-weight:700;font-size:.78rem;color:var(--accent)}
@media(max-width:820px){.db{grid-template-columns:1fr}.side{flex-direction:row;align-items:center;overflow-x:auto;border-right:0;border-bottom:1px solid var(--line)}.side nav{flex-direction:row}.panels{grid-template-columns:1fr}}
`, b.String()
}
