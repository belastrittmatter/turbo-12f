package ui

import (
	"fmt"
	"hash/fnv"
	"html"
	"math"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// The mock UI is served as its own HTML document inside a sandboxed iframe. Everything on the page is drawn from
// the factory's structured spec: text is escaped, colors are checked against #RRGGBB, pictures are SVG and
// gradients. Nothing loads from the network.

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var fontStacks = map[string]string{
	"sans":    `ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",sans-serif`,
	"serif":   `ui-serif,Georgia,Cambria,"Times New Roman",serif`,
	"mono":    `ui-monospace,"SF Mono",Menlo,Consolas,"Liberation Mono",monospace`,
	"rounded": `ui-rounded,"SF Pro Rounded","Hiragino Maru Gothic ProN",Nunito,"Varela Round",system-ui,sans-serif`,
	"display": `"Avenir Next Condensed","Arial Narrow","Franklin Gothic Medium",Impact,"Trebuchet MS",system-ui,sans-serif`,
}

type mockCtx struct {
	spec   rolecontext.MockUISpec
	scr    rolecontext.MockScreen
	idx    int
	device string
	now    time.Time
	rnd    *rand.Rand
	th     rolecontext.MockTheme
	design mockDesign
	// designAsked is the design the viewer asked for ("" lets the template pick); links keep it so a screen change
	// does not change the skin.
	designAsked string
}

func esc(s string) string { return html.EscapeString(s) }

func validColor(c, fallback string) string {
	if colorRe.MatchString(c) {
		return strings.ToLower(c)
	}
	return fallback
}

func safeTheme(t rolecontext.MockTheme) rolecontext.MockTheme {
	return rolecontext.MockTheme{
		Background: validColor(t.Background, "#0f172a"), Surface: validColor(t.Surface, "#1e293b"),
		Text: validColor(t.Text, "#f8fafc"), Muted: validColor(t.Muted, "#94a3b8"),
		Primary: validColor(t.Primary, "#6366f1"), Secondary: validColor(t.Secondary, "#ec4899"), Accent: validColor(t.Accent, "#f59e0b"),
	}
}

func rgb(hex string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)
}

func rgba(hex string, a float64) string {
	r, g, b := rgb(hex)
	return fmt.Sprintf("rgba(%d,%d,%d,%.2f)", int(r), int(g), int(b), a)
}

// mix blends two colors; t is the share of b.
func mix(a, b string, t float64) string {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	f := func(x, y float64) int { return int(math.Round(x + (y-x)*t)) }
	return fmt.Sprintf("#%02x%02x%02x", f(ar, br), f(ag, bg), f(ab, bb))
}

func readableOn(bg string) string {
	if rolecontext.Contrast(bg, "#ffffff") >= rolecontext.Contrast(bg, "#0b0b12") {
		return "#ffffff"
	}
	return "#0b0b12"
}

func (c *mockCtx) palette() []string {
	return []string{c.th.Primary, c.th.Secondary, c.th.Accent}
}

func (c *mockCtx) pick() string { p := c.palette(); return p[c.rnd.IntN(len(p))] }

func (c *mockCtx) screenURL(id string) string {
	u := "?screen=" + id + "&device=" + c.device
	if c.designAsked != "" {
		u += "&design=" + c.designAsked
	}
	return u
}

func (c *mockCtx) nav(extra string) string {
	var b strings.Builder
	for i, s := range c.spec.Screens {
		cls := ""
		if i == c.idx {
			cls = ` class="on"`
		}
		fmt.Fprintf(&b, `<a%s href="%s" data-screen="%s">%s</a>`, cls, esc(c.screenURL(s.ID)), esc(s.ID), esc(s.Name))
	}
	return b.String() + extra
}

// cover is a picture drawn with gradients and an emoji: product photos, post covers, project thumbnails.
func (c *mockCtx) cover(i int, emoji, class string) string {
	p := c.palette()
	a, b := p[i%3], p[(i+1)%3]
	if emoji == "" {
		emoji = []string{"✦", "◆", "●", "▲"}[i%4]
	}
	angle := 120 + 37*i%180
	return fmt.Sprintf(`<div class="cover %s" style="background:linear-gradient(%ddeg,%s,%s)"><svg viewBox="0 0 200 120" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><circle cx="%d" cy="%d" r="%d" fill="%s"/><circle cx="%d" cy="%d" r="%d" fill="%s"/><path d="M0 120 Q60 %d 120 100 T200 %d V120Z" fill="%s"/></svg><span>%s</span></div>`,
		class, angle, a, b, 30+i*37%140, 30+i*23%60, 28+i*7%26, rgba("#ffffff", .18), 150-i*29%90, 80-i*11%40, 18+i*5%20, rgba("#000000", .12),
		60+i*13%30, 70+i*9%30, rgba("#000000", .18), esc(emoji))
}

func (c *mockCtx) seedFor(extra string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(c.spec.Brand + c.spec.Template + extra))
	return int64(h.Sum64() >> 1)
}

// decor draws the mood's artwork as a full-bleed SVG layer.
func (c *mockCtx) decor() string {
	if !c.design.Brand {
		return c.racingDecor()
	}
	r := c.rnd
	th := c.th
	var b strings.Builder
	b.WriteString(`<svg class="decor" viewBox="0 0 1200 700" preserveAspectRatio="xMidYMid slice" aria-hidden="true">`)
	fmt.Fprintf(&b, `<defs><radialGradient id="glow"><stop offset="0" stop-color="%s" stop-opacity=".55"/><stop offset="1" stop-color="%s" stop-opacity="0"/></radialGradient></defs>`, th.Primary, th.Primary)
	switch c.spec.Mood {
	case "festive":
		fmt.Fprintf(&b, `<circle cx="300" cy="260" r="360" fill="url(#glow)"/><circle cx="930" cy="200" r="320" fill="url(#glow)" opacity=".7"/>`)
		for range 4 {
			cx, cy := 120+r.Float64()*960, 90+r.Float64()*300
			col := c.pick()
			rad := 50 + r.Float64()*60
			n := 14 + r.IntN(6)
			for k := range n {
				ang := float64(k) / float64(n) * 2 * math.Pi
				x1, y1 := cx+math.Cos(ang)*rad*.35, cy+math.Sin(ang)*rad*.35
				x2, y2 := cx+math.Cos(ang)*rad, cy+math.Sin(ang)*rad
				fmt.Fprintf(&b, `<line x1="%.0f" y1="%.0f" x2="%.0f" y2="%.0f" stroke="%s" stroke-width="3" stroke-linecap="round" opacity=".9"/><circle cx="%.0f" cy="%.0f" r="3.5" fill="%s"/>`, x1, y1, x2, y2, col, cx+math.Cos(ang)*rad*1.18, cy+math.Sin(ang)*rad*1.18, col)
			}
			fmt.Fprintf(&b, `<circle cx="%.0f" cy="%.0f" r="6" fill="%s"/>`, cx, cy, col)
		}
		for range 46 {
			fmt.Fprintf(&b, `<rect x="%.0f" y="%.0f" width="%d" height="%d" rx="2" fill="%s" opacity=".85" transform="rotate(%d %.0f %.0f)"/>`,
				r.Float64()*1200, r.Float64()*700, 6+r.IntN(8), 10+r.IntN(10), c.pick(), r.IntN(180), r.Float64()*1200, r.Float64()*700)
		}
		for range 7 {
			x, y, s := r.Float64()*1200, r.Float64()*700, 8+r.Float64()*14
			fmt.Fprintf(&b, `<path d="M%.0f %.0f l%.1f %.1f l%.1f %.1f l%.1f %.1f l%.1f %.1f Z" fill="%s"/>`, x, y-s, s*.25, s*.75, s*.75, s*.25, -s*.75, s*.25, -s*.25, s*.75, th.Accent)
		}
	case "dark":
		fmt.Fprintf(&b, `<circle cx="220" cy="180" r="380" fill="url(#glow)"/><circle cx="1000" cy="520" r="340" fill="url(#glow)" opacity=".6"/>`)
		for range 110 {
			fmt.Fprintf(&b, `<circle cx="%.0f" cy="%.0f" r="%.1f" fill="#fff" opacity="%.2f"/>`, r.Float64()*1200, r.Float64()*700, .5+r.Float64()*1.8, .25+r.Float64()*.7)
		}
	case "playful":
		for range 8 {
			fmt.Fprintf(&b, `<ellipse cx="%.0f" cy="%.0f" rx="%.0f" ry="%.0f" fill="%s" opacity="%.2f" transform="rotate(%d)"/>`, r.Float64()*1200, r.Float64()*700, 60+r.Float64()*110, 50+r.Float64()*90, c.pick(), .16+r.Float64()*.22, r.IntN(90))
		}
		for range 5 {
			x, y := r.Float64()*1100, r.Float64()*600
			fmt.Fprintf(&b, `<path d="M%.0f %.0f q18 -26 36 0 t36 0 t36 0" fill="none" stroke="%s" stroke-width="5" stroke-linecap="round" opacity=".7"/>`, x, y, c.pick())
			fmt.Fprintf(&b, `<polygon points="%.0f,%.0f %.0f,%.0f %.0f,%.0f" fill="%s" opacity=".6"/>`, x+80, y+90, x+110, y+140, x+50, y+140, c.pick())
			fmt.Fprintf(&b, `<circle cx="%.0f" cy="%.0f" r="14" fill="none" stroke="%s" stroke-width="5" opacity=".7"/>`, r.Float64()*1200, r.Float64()*700, c.pick())
		}
	case "calm":
		fmt.Fprintf(&b, `<circle cx="900" cy="170" r="190" fill="%s" opacity=".35"/><circle cx="180" cy="120" r="110" fill="%s" opacity=".3"/>`, th.Secondary, th.Accent)
		for i, op := range []float64{.28, .42, .6} {
			y := 470 + float64(i)*70
			fmt.Fprintf(&b, `<path d="M0 %.0f C220 %.0f 360 %.0f 600 %.0f S980 %.0f 1200 %.0f V700 H0Z" fill="%s" opacity="%.2f"/>`, y, y-60, y+50, y-10, y-70, y, []string{th.Primary, th.Secondary, th.Primary}[i], op)
		}
	case "bold":
		fmt.Fprintf(&b, `<polygon points="640,0 1200,0 1200,700 330,700" fill="%s" opacity=".9"/><polygon points="860,0 1200,0 1200,420" fill="%s" opacity=".95"/><circle cx="170" cy="560" r="150" fill="%s"/>`, th.Primary, th.Secondary, th.Accent)
		for i := range 5 {
			fmt.Fprintf(&b, `<rect x="%d" y="80" width="14" height="520" fill="%s" opacity=".25" transform="skewX(-18)"/>`, 80+i*36, th.Text)
		}
	case "elegant":
		for i := 1; i <= 7; i++ {
			fmt.Fprintf(&b, `<circle cx="960" cy="260" r="%d" fill="none" stroke="%s" stroke-width="1.2" opacity="%.2f"/>`, 40+i*46, th.Accent, .5-float64(i)*.05)
		}
		for i := range 5 {
			fmt.Fprintf(&b, `<line x1="0" y1="%d" x2="1200" y2="%d" stroke="%s" stroke-width="1" opacity=".16"/>`, 120+i*130, 120+i*130, th.Text)
		}
		for i := range 60 {
			fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="1.6" fill="%s" opacity=".35"/>`, 40+(i%12)*14, 520+(i/12)*14, th.Accent)
		}
	case "techy":
		for i := 0; i <= 20; i++ {
			fmt.Fprintf(&b, `<line x1="%d" y1="0" x2="%d" y2="700" stroke="%s" stroke-width="1" opacity=".12"/>`, i*60, i*60, th.Primary)
		}
		for i := 0; i <= 12; i++ {
			fmt.Fprintf(&b, `<line x1="0" y1="%d" x2="1200" y2="%d" stroke="%s" stroke-width="1" opacity=".12"/>`, i*60, i*60, th.Primary)
		}
		for range 6 {
			x, y := float64(r.IntN(18))*60, float64(r.IntN(10))*60
			col := c.pick()
			fmt.Fprintf(&b, `<polyline points="%.0f,%.0f %.0f,%.0f %.0f,%.0f %.0f,%.0f" fill="none" stroke="%s" stroke-width="2" opacity=".8"/><circle cx="%.0f" cy="%.0f" r="6" fill="%s"/><circle cx="%.0f" cy="%.0f" r="12" fill="none" stroke="%s" opacity=".5"/>`,
				x, y, x+120, y, x+120, y+120, x+240, y+120, col, x+240, y+120, col, x+240, y+120, col)
		}
	default: // warm
		fmt.Fprintf(&b, `<circle cx="960" cy="190" r="260" fill="url(#glow)"/><circle cx="960" cy="190" r="86" fill="%s"/>`, th.Accent)
		for i := range 12 {
			ang := float64(i) / 12 * 2 * math.Pi
			fmt.Fprintf(&b, `<line x1="%.0f" y1="%.0f" x2="%.0f" y2="%.0f" stroke="%s" stroke-width="5" stroke-linecap="round" opacity=".6"/>`, 960+math.Cos(ang)*118, 190+math.Sin(ang)*118, 960+math.Cos(ang)*160, 190+math.Sin(ang)*160, th.Accent)
		}
		fmt.Fprintf(&b, `<path d="M0 560 Q300 440 560 540 T1200 500 V700 H0Z" fill="%s" opacity=".55"/><path d="M0 620 Q340 520 700 610 T1200 580 V700 H0Z" fill="%s" opacity=".75"/>`, th.Secondary, th.Primary)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// racingDecor is the artwork of the turbo-12f designs: a glow, a circuit with its kerbs and a chequered corner.
func (c *mockCtx) racingDecor() string {
	th := c.th
	var b strings.Builder
	b.WriteString(`<svg class="decor" viewBox="0 0 1200 700" preserveAspectRatio="xMidYMid slice" aria-hidden="true">`)
	fmt.Fprintf(&b, `<defs><radialGradient id="glow"><stop offset="0" stop-color="%s" stop-opacity=".4"/><stop offset="1" stop-color="%s" stop-opacity="0"/></radialGradient></defs>`, th.Primary, th.Primary)
	b.WriteString(`<circle cx="900" cy="170" r="420" fill="url(#glow)"/>`)
	const circuit = "M170 520C170 390 330 370 430 310S570 150 730 170 990 230 1020 370 910 560 770 540 570 600 430 620 170 650 170 520Z"
	fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="16" stroke-opacity=".22" stroke-linejoin="round"/>`, circuit, th.Primary)
	fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="16" stroke-opacity=".5" stroke-dasharray="14 14" stroke-linejoin="round"/>`, circuit, th.Text)
	fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="3" stroke-opacity=".8" stroke-linejoin="round" stroke-dasharray="520 1800"/>`, circuit, th.Primary)
	fmt.Fprintf(&b, `<circle cx="430" cy="310" r="9" fill="%s"/><circle cx="430" cy="310" r="18" fill="none" stroke="%s" stroke-opacity=".5"/>`, th.Primary, th.Primary)
	for i := range 40 {
		if (i/8+i%8)%2 == 0 {
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="22" height="22" fill="%s" opacity=".14"/>`, 1200-8*22+i%8*22, i/8*22, th.Text)
		}
	}
	b.WriteString(`</svg>`)
	return b.String()
}

const baseCSS = `*{box-sizing:border-box;margin:0;padding:0}
html{scroll-behavior:smooth}
body{background:var(--bg);color:var(--text);font-family:var(--font);line-height:1.5;-webkit-font-smoothing:antialiased;overflow-x:hidden;position:relative;min-height:100vh}
a{color:inherit;text-decoration:none}
button{font:inherit;cursor:pointer;border:0;color:inherit;background:none}
img,svg{display:block;max-width:100%}
.btn{display:inline-flex;align-items:center;justify-content:center;gap:.5rem;padding:.85rem 1.6rem;border-radius:999px;background:var(--grad);color:var(--on-primary);font-weight:700;letter-spacing:.01em;box-shadow:0 12px 32px -12px var(--primary);transition:transform .15s}
.btn:hover{transform:translateY(-2px)}
.btn.ghost{background:transparent;border:2px solid currentColor;box-shadow:none;color:var(--text)}
header nav{display:flex;gap:.4rem;flex-wrap:wrap}
header nav a{padding:.35rem .9rem;border-radius:999px;font-size:.9rem;font-weight:600;opacity:.75;white-space:nowrap}
header nav a.on{opacity:1;background:var(--glass);border:1px solid var(--line)}
.decor{position:absolute;inset:0;width:100%;height:100%;pointer-events:none;z-index:0}
.cover{position:relative;overflow:hidden;display:grid;place-items:center}
.cover svg{position:absolute;inset:0;width:100%;height:100%}
.cover span{position:relative;font-size:3rem;filter:drop-shadow(0 6px 10px rgba(0,0,0,.25))}
.pill{display:inline-block;padding:.3rem .9rem;border-radius:999px;background:var(--glass);border:1px solid var(--line);font-size:.78rem;font-weight:700;letter-spacing:.14em;text-transform:uppercase}
a:focus-visible,button:focus-visible{outline:2px solid var(--primary);outline-offset:2px}
.row-toggle{cursor:pointer}
.row-toggle.on{outline:2px solid var(--accent)}
html.t12-cm,html.t12-cm *{cursor:crosshair!important}
.t12-hl{outline:2px dashed #e11d48!important;outline-offset:2px;background-image:linear-gradient(rgba(225,29,72,.08),rgba(225,29,72,.08))}
#t12-pins{position:absolute;left:0;top:0;width:0;height:0;z-index:2147483000}
.t12-pin{position:absolute;width:28px;height:28px;margin:-14px 0 0 -14px;border-radius:50%;background:#e11d48;color:#fff;border:2px solid #fff;font:700 13px/24px ui-sans-serif,system-ui,sans-serif;text-align:center;box-shadow:0 4px 12px rgba(0,0,0,.4);cursor:pointer;pointer-events:auto}
.t12-pin.done{background:#64748b;opacity:.75}
.t12-pin.on{box-shadow:0 0 0 4px rgba(225,29,72,.35),0 4px 12px rgba(0,0,0,.4)}
.t12-pin.done.on{box-shadow:0 0 0 4px rgba(100,116,139,.4),0 4px 12px rgba(0,0,0,.4)}
`

// frameScript runs in the sandbox (no same-origin, no network). It ticks countdowns, plays the tiny game, and speaks
// to the viewer: the viewer turns comment mode on, the page reports clicks as pins and draws the pins it is given.
const frameScript = `(function(){
var P=window.parent,cm=false,pins=[],active='';
function post(m){m.t12=1;P.postMessage(m,'*')}
function q(s,r){return Array.prototype.slice.call((r||document).querySelectorAll(s))}
q('[data-target]').forEach(function(el){var t=new Date(el.getAttribute('data-target'));function set(k,v){var n=el.querySelector('[data-u="'+k+'"]');if(n)n.textContent=String(v).padStart(2,'0')}
function tick(){var s=Math.max(0,Math.floor((t-Date.now())/1000));set('d',Math.floor(s/86400));set('h',Math.floor(s%86400/3600));set('m',Math.floor(s%3600/60));set('s',s%60)}tick();setInterval(tick,1000)});
q('[data-screen]').forEach(function(a){a.addEventListener('click',function(e){e.preventDefault();if(cm)return;post({type:'screen',id:a.getAttribute('data-screen')})})});
q('[data-toggle]').forEach(function(el){el.addEventListener('click',function(){el.classList.toggle('on')})});
q('[data-add]').forEach(function(b){b.addEventListener('click',function(){var c=document.querySelector('[data-cart]');if(c)c.textContent=String(+c.textContent+1);b.textContent='Added ✓'})});
var game=document.querySelector('[data-game]');
if(game){var cells=q('.cell',game),score=0,left=20,timer=0,lit=-1,go=false,sc=game.querySelector('[data-score]'),tm=game.querySelector('[data-time]'),st=game.querySelector('[data-start]');
function show(){if(lit>=0)cells[lit].classList.remove('lit');lit=Math.floor(Math.random()*cells.length);cells[lit].classList.add('lit')}
function end(){go=false;clearInterval(timer);if(lit>=0)cells[lit].classList.remove('lit');lit=-1;st.textContent='Play again'}
st.addEventListener('click',function(){if(cm)return;score=0;left=20;go=true;sc.textContent='0';tm.textContent=left;show();st.textContent='Go!';clearInterval(timer);timer=setInterval(function(){left--;tm.textContent=left;if(left<=0)end();else if(left%2===0)show()},1000)});
cells.forEach(function(c,i){c.addEventListener('click',function(){if(cm||!go||i!==lit)return;score++;sc.textContent=score;show()})})}
function sel(el){var p=[];while(el&&el.nodeType===1&&el!==document.body&&p.length<7){var s=el.tagName.toLowerCase();if(el.id&&/^[A-Za-z][\w-]*$/.test(el.id)){p.unshift('#'+el.id);break}var i=1,x=el;while((x=x.previousElementSibling))if(x.tagName===el.tagName)i++;p.unshift(s+':nth-of-type('+i+')');el=el.parentElement}return 'body > '+p.join(' > ')}
function label(el){var t=el.getAttribute('aria-label')||el.getAttribute('alt')||(el.innerText||el.textContent||'');return t.replace(/\s+/g,' ').trim().slice(0,70)}
var hl=null;function clear(){if(hl){hl.classList.remove('t12-hl');hl=null}}
document.addEventListener('mouseover',function(e){if(!cm)return;var el=e.target;if(el.closest('#t12-pins'))return;clear();hl=el;el.classList.add('t12-hl')},true);
document.addEventListener('mouseout',function(e){if(cm&&e.target===hl)clear()},true);
document.addEventListener('click',function(e){if(!cm)return;var el=e.target;if(el.closest&&el.closest('.t12-pin'))return;e.preventDefault();e.stopPropagation();clear();
var r=el.getBoundingClientRect(),de=document.documentElement,w=Math.max(de.scrollWidth,1),h=Math.max(de.scrollHeight,1);
post({type:'pin',selector:sel(el),label:label(el),x:r.width?(e.clientX-r.left)/r.width:.5,y:r.height?(e.clientY-r.top)/r.height:.5,pageX:(e.clientX+scrollX)/w,pageY:(e.clientY+scrollY)/h,viewW:innerWidth,viewH:h})},true);
function typing(t){return !!t&&(t.isContentEditable||/^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))}
function tabbable(){return q('a[href],button,[tabindex]').filter(function(el){return el.tabIndex>=0&&el.offsetParent!==null})}
document.addEventListener('keydown',function(e){if(e.defaultPrevented||e.ctrlKey||e.metaKey||e.altKey||typing(e.target))return;
if(e.key==='Tab'){var f=tabbable(),a=document.activeElement;if(!f.length||(!e.shiftKey&&a===f[f.length-1])||(e.shiftKey&&(a===f[0]||a===document.body||a===document.documentElement))){e.preventDefault();post({type:'tab',shift:e.shiftKey})}return}
if(e.key==='Escape'||e.key==='ArrowLeft'||e.key==='ArrowRight'||e.key==='c'||e.key==='C'){e.preventDefault();post({type:'key',key:e.key})}});
var layer=document.createElement('div');layer.id='t12-pins';document.body.appendChild(layer);
function draw(){layer.textContent='';var de=document.documentElement;pins.forEach(function(p){var x,y,el=null;try{el=document.querySelector(p.selector)}catch(_){}
if(el){var r=el.getBoundingClientRect();x=r.left+scrollX+r.width*p.x;y=r.top+scrollY+r.height*p.y}else{x=p.pageX*de.scrollWidth;y=p.pageY*de.scrollHeight}
var b=document.createElement('button');b.type='button';b.className='t12-pin'+(p.resolved?' done':'')+(p.id===active?' on':'');b.textContent=p.n;b.style.left=x+'px';b.style.top=y+'px';b.setAttribute('aria-label','Comment '+p.n);
b.addEventListener('click',function(e){e.stopPropagation();post({type:'focus',id:p.id})});layer.appendChild(b)})}
addEventListener('resize',draw);addEventListener('load',draw);
addEventListener('message',function(e){if(e.source!==P||!e.data||!e.data.t12)return;var m=e.data;
if(m.type==='mode'){cm=!!m.comment;document.documentElement.classList.toggle('t12-cm',cm);if(!cm)clear()}
if(m.type==='pins'){pins=m.pins||[];active=m.active||'';draw();if(m.scroll){var on=layer.querySelector('.t12-pin.on');if(on)scrollTo({top:Math.max(0,on.offsetTop-innerHeight/3),behavior:'smooth'})}}});
post({type:'ready',h:document.documentElement.scrollHeight});
})();`

// mockNote is a page that says in words why there is no mock to show, so a frame that cannot draw one is never
// a blank white rectangle.
func mockNote(msg string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Mock UI</title>` +
		`<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f8fafc;color:#0f172a;font-family:` + fontStacks["sans"] +
		`}p{max-width:28rem;padding:2rem;text-align:center;line-height:1.5}</style></head><body><p>` + esc(msg) + `</p></body></html>`
}

// renderMockUI builds one screen of the mock as a complete HTML document.
func renderMockUI(spec rolecontext.MockUISpec, screenID, device, design, nonce string, now time.Time) string {
	if len(spec.Screens) == 0 {
		return mockNote("This mock has no screens to show yet.")
	}
	idx := 0
	for i, s := range spec.Screens {
		if s.ID == screenID {
			idx = i
		}
	}
	switch device {
	case "tablet", "mobile":
	default:
		device = "desktop"
	}
	d := designFor(spec, design)
	if d.ID != design {
		design = ""
	}
	c := &mockCtx{spec: spec, scr: spec.Screens[idx], idx: idx, device: device, now: now, th: d.theme(spec.Theme), design: d, designAsked: design}
	c.rnd = rand.New(rand.NewPCG(uint64(c.seedFor(c.scr.ID)), 0x5eed))
	th := c.th
	line := rgba(th.Text, .16)
	if !d.Brand {
		line = d.pal.BorderHex
	}
	vars := fmt.Sprintf(`:root{--bg:%s;--surface:%s;--text:%s;--muted:%s;--primary:%s;--secondary:%s;--accent:%s;--on-primary:%s;--on-p:%s;--font:%s;--grad:linear-gradient(135deg,%s,%s);--glass:%s;--line:%s;--p-soft:%s;--chq-c:%s;%s}`,
		th.Background, th.Surface, th.Text, th.Muted, th.Primary, th.Secondary, th.Accent, readableOn(mix(th.Primary, th.Secondary, .5)), readableOn(th.Primary), d.font(spec.Font),
		th.Primary, th.Secondary, rgba(th.Text, .08), line, rgba(th.Primary, .18), rgba(th.Text, .07), d.statusVars(th.Background))
	css, body := c.template()
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html><html lang="en" data-device="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>%s%s%s</style></head><body class="t-%s" data-design="%s">%s<script nonce="%s">%s</script></body></html>`,
		device, esc(spec.Brand+" · "+c.scr.Name), vars, baseCSS, css, esc(spec.Template), d.ID, body, esc(nonce), frameScript)
	return b.String()
}
