package main

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/Roboto-Medium.ttf
var ttfSans []byte

//go:embed fonts/RobotoMono-Medium.ttf
var ttfMono []byte

// ---------- text with a glyph cache: each glyph is rasterized once ----------

type glyph struct {
	mask *image.Alpha
	off  image.Point
	adv  int
}

type Text struct {
	face   font.Face
	cache  map[rune]*glyph
	ascent int
}

func newText(f *opentype.Font, size float64) *Text {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return &Text{face: face, cache: map[rune]*glyph{}, ascent: face.Metrics().Ascent.Ceil()}
}

func (t *Text) g(r rune) *glyph {
	if g := t.cache[r]; g != nil {
		return g
	}
	dr, mask, mp, adv, ok := t.face.Glyph(fixed.P(0, 0), r)
	g := &glyph{adv: adv.Round()}
	if ok && !dr.Empty() {
		a := image.NewAlpha(image.Rect(0, 0, dr.Dx(), dr.Dy()))
		draw.Draw(a, a.Bounds(), mask, mp, draw.Src)
		g.mask, g.off = a, dr.Min
	}
	t.cache[r] = g
	return g
}

func (t *Text) Width(s string) int {
	w := 0
	for _, r := range s {
		w += t.g(r).adv
	}
	return w
}

// Draw writes s with its top-left corner at (x, y) and returns the x after it.
func (t *Text) Draw(dst *image.RGBA, x, y int, s string, c color.RGBA) int {
	src := &image.Uniform{c}
	base := y + t.ascent
	for _, r := range s {
		g := t.g(r)
		if g.mask != nil {
			p := image.Pt(x, base).Add(g.off)
			draw.DrawMask(dst, image.Rectangle{p, p.Add(g.mask.Rect.Size())}, src, image.Point{}, g.mask, image.Point{}, draw.Over)
		}
		x += g.adv
	}
	return x
}

func (t *Text) DrawRight(dst *image.RGBA, right, y int, s string, c color.RGBA) {
	t.Draw(dst, right-t.Width(s), y, s, c)
}

func (t *Text) DrawCenter(dst *image.RGBA, cx, y int, s string, c color.RGBA) {
	t.Draw(dst, cx-t.Width(s)/2, y, s, c)
}

// ---------- shapes ----------

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

func fill(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(dst, r, &image.Uniform{c}, image.Point{}, draw.Src)
}

// roundRect fills r with anti-aliased corners of radius rad.
func roundRect(dst *image.RGBA, r image.Rectangle, rad int, c color.RGBA) {
	rad = min(rad, r.Dx()/2, r.Dy()/2)
	fill(dst, image.Rect(r.Min.X+rad, r.Min.Y, r.Max.X-rad, r.Max.Y), c)
	fill(dst, image.Rect(r.Min.X, r.Min.Y+rad, r.Min.X+rad, r.Max.Y-rad), c)
	fill(dst, image.Rect(r.Max.X-rad, r.Min.Y+rad, r.Max.X, r.Max.Y-rad), c)
	fr := float64(rad)
	for dy := 0; dy < rad; dy++ {
		for dx := 0; dx < rad; dx++ {
			d := math.Hypot(fr-float64(dx)-0.5, fr-float64(dy)-0.5)
			a := math.Max(0, math.Min(1, fr-d+0.5))
			if a == 0 {
				continue
			}
			for _, p := range [4]image.Point{
				{r.Min.X + dx, r.Min.Y + dy}, {r.Max.X - 1 - dx, r.Min.Y + dy},
				{r.Min.X + dx, r.Max.Y - 1 - dy}, {r.Max.X - 1 - dx, r.Max.Y - 1 - dy},
			} {
				blend(dst, p, c, a)
			}
		}
	}
}

func blend(dst *image.RGBA, p image.Point, c color.RGBA, a float64) {
	if !p.In(dst.Rect) {
		return
	}
	i := dst.PixOffset(p.X, p.Y)
	px := dst.Pix[i : i+3 : i+3]
	px[0] = uint8(float64(px[0])*(1-a) + float64(c.R)*a)
	px[1] = uint8(float64(px[1])*(1-a) + float64(c.G)*a)
	px[2] = uint8(float64(px[2])*(1-a) + float64(c.B)*a)
}

// arrow draws a 9×8 triangle pointing up or down, top-left at (x, y).
func arrow(dst *image.RGBA, x, y int, up bool, c color.RGBA) {
	for i := 0; i < 8; i++ {
		row := i
		if !up {
			row = 7 - i
		}
		half := row / 2
		fill(dst, image.Rect(x+4-half, y+i, x+5+half, y+i+1), c)
	}
}

// card draws a panel with a 1 px border.
func card(dst *image.RGBA, r image.Rectangle) {
	roundRect(dst, r, 8, cBorder)
	roundRect(dst, r.Inset(1), 7, cCard)
}

// bar draws a progress bar filled to pct %.
func bar(dst *image.RGBA, r image.Rectangle, pct float64, c color.RGBA) {
	roundRect(dst, r, r.Dy()/2, cTrack)
	if w := int(float64(r.Dx())*math.Max(0, math.Min(100, pct))/100 + 0.5); w >= r.Dy() {
		roundRect(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Max.Y), r.Dy()/2, c)
	}
}

// ---------- the dashboard (480×320) ----------

var (
	cBg     = rgb(0x0d1117)
	cCard   = rgb(0x161b22)
	cBorder = rgb(0x2a313c)
	cTrack  = rgb(0x2a313c)
	cText   = rgb(0xe6edf3)
	cDim    = rgb(0x8b949e)
	cCPU    = rgb(0x39c5e8)
	cRAM    = rgb(0xa78bfa)
	cDisk   = rgb(0xf5b83d)
	cNet    = rgb(0x58a6ff)
	cSys    = rgb(0x3fb950)
	cHot    = rgb(0xf85149)
)

// widget is a region redrawn and resent only when its key (the text it shows) changes.
type widget struct {
	r    image.Rectangle
	bg   color.RGBA
	key  func() string
	draw func(dst *image.RGBA, r image.Rectangle)
	last string
}

type UI struct {
	img                        *image.RGBA
	widgets                    []*widget
	sTitle, sSmall, sLabel     *Text
	mBig, mClock, mVal, mSmall *Text
	name, tag                  string
	st                         *Stats
}

func NewUI(w, h int, name, tag string, st *Stats) *UI {
	sans, err := opentype.Parse(ttfSans)
	if err != nil {
		panic(err)
	}
	mono, err := opentype.Parse(ttfMono)
	if err != nil {
		panic(err)
	}
	u := &UI{
		img:    image.NewRGBA(image.Rect(0, 0, w, h)),
		sTitle: newText(sans, 22), sLabel: newText(sans, 14), sSmall: newText(sans, 11),
		mBig: newText(mono, 30), mClock: newText(mono, 26), mVal: newText(mono, 13), mSmall: newText(mono, 11),
		name: name, tag: tag, st: st,
	}
	u.layout()
	return u
}

// gauge is one of the CPU / RAM / SSD cards.
func (u *UI) gauge(x int, title string, c color.RGBA, sub func() string, pct func() float64, foot func() string) {
	r := image.Rect(x, 64, x+144, 198)
	u.static(func(d *image.RGBA) {
		card(d, r)
		u.sLabel.Draw(d, x+12, r.Min.Y+9, title, c)
	})
	u.add(image.Rect(x+60, r.Min.Y+8, x+136, r.Min.Y+26), cCard, sub, func(d *image.RGBA, w image.Rectangle) {
		u.sSmall.DrawRight(d, w.Max.X, w.Min.Y+3, sub(), cDim)
	})
	u.add(image.Rect(x+8, r.Min.Y+32, x+136, r.Max.Y-8), cCard,
		func() string { return fmt.Sprintf("%.0f|%s", pct(), foot()) },
		func(d *image.RGBA, w image.Rectangle) {
			p := pct()
			u.mBig.DrawCenter(d, w.Min.X+w.Dx()/2, w.Min.Y+6, fmt.Sprintf("%.0f%%", p), cText)
			col := c
			if p >= 90 {
				col = cHot
			}
			bar(d, image.Rect(w.Min.X+4, w.Min.Y+52, w.Max.X-4, w.Min.Y+60), p, col)
			u.mVal.DrawCenter(d, w.Min.X+w.Dx()/2, w.Min.Y+72, foot(), cDim)
		})
}

func (u *UI) layout() {
	s := u.st
	u.static(func(d *image.RGBA) {
		fill(d, d.Rect, cBg)
		x := u.sTitle.Draw(d, 14, 8, u.name, cText)
		if u.tag != "" {
			tw := u.sSmall.Width(u.tag)
			pill := image.Rect(x+10, 13, x+10+tw+14, 31)
			roundRect(d, pill, 9, rgb(0x0f3b3f))
			u.sSmall.Draw(d, pill.Min.X+7, pill.Min.Y+3, u.tag, rgb(0x5eead4))
		}
		host, _ := os.Hostname()
		u.sSmall.Draw(d, 14, 38, host, cDim)
		fill(d, image.Rect(12, 56, 468, 57), cBorder)
	})
	// clock
	u.add(image.Rect(300, 4, 468, 54), cBg, func() string { return time.Now().Format("15:04:05") },
		func(d *image.RGBA, r image.Rectangle) {
			now := time.Now()
			u.mClock.DrawRight(d, r.Max.X, r.Min.Y+2, now.Format("15:04:05"), cText)
			u.sSmall.DrawRight(d, r.Max.X, r.Min.Y+34, now.Format("Mon, 02 Jan 2006"), cDim)
		})

	u.gauge(12, "CPU", cCPU, func() string { return s.CPUName }, func() float64 { return s.CPUPct },
		func() string {
			if s.CPUTemp > 0 {
				return fmt.Sprintf("%.0f°C  %.2f GHz", s.CPUTemp, s.CPUGHz)
			}
			return fmt.Sprintf("%.2f GHz", s.CPUGHz)
		})
	u.gauge(168, "RAM", cRAM, func() string { return gb(s.MemTotal, 0) + " GB" }, func() float64 { return pctOf(s.MemUsed, s.MemTotal) },
		func() string { return gb(s.MemUsed, 1) + " / " + gb(s.MemTotal, 1) + " GB" })
	u.gauge(324, "SSD", cDisk, func() string { return gb(s.DiskTotal, 0) + " GB" }, func() float64 { return pctOf(s.DiskUsed, s.DiskTotal) },
		func() string { return gb(s.DiskUsed, 1) + " / " + gb(s.DiskTotal, 0) + " GB" })

	// network
	nr := image.Rect(12, 206, 236, 308)
	u.static(func(d *image.RGBA) {
		card(d, nr)
		u.sLabel.Draw(d, nr.Min.X+12, nr.Min.Y+9, "NETWORK", cNet)
	})
	u.add(image.Rect(nr.Min.X+90, nr.Min.Y+8, nr.Max.X-8, nr.Min.Y+28), cCard, func() string { return s.IP },
		func(d *image.RGBA, r image.Rectangle) { u.mVal.DrawRight(d, r.Max.X, r.Min.Y+3, s.IP, cDim) })
	u.add(image.Rect(nr.Min.X+8, nr.Min.Y+34, nr.Max.X-8, nr.Max.Y-6), cCard,
		func() string { return s.Iface + rate(s.RxRate) + rate(s.TxRate) },
		func(d *image.RGBA, r image.Rectangle) {
			iface := s.Iface
			if iface == "" {
				iface = "offline"
			}
			u.sLabel.Draw(d, r.Min.X+4, r.Min.Y+4, iface, cDim)
			arrow(d, r.Min.X+5, r.Min.Y+37, false, cSys)
			u.mVal.DrawRight(d, r.Min.X+100, r.Min.Y+33, rate(s.RxRate), cText)
			arrow(d, r.Min.X+113, r.Min.Y+37, true, cDisk)
			u.mVal.DrawRight(d, r.Max.X-4, r.Min.Y+33, rate(s.TxRate), cText)
		})

	// system
	sr := image.Rect(244, 206, 468, 308)
	u.static(func(d *image.RGBA) {
		card(d, sr)
		u.sLabel.Draw(d, sr.Min.X+12, sr.Min.Y+9, "SYSTEM", cSys)
		u.sLabel.Draw(d, sr.Min.X+12, sr.Min.Y+38, "Uptime", cDim)
		u.sLabel.Draw(d, sr.Min.X+12, sr.Min.Y+66, "Load", cDim)
		fill(d, image.Rect(sr.Min.X+12, sr.Min.Y+60, sr.Max.X-12, sr.Min.Y+61), cBorder)
	})
	u.add(image.Rect(sr.Min.X+70, sr.Min.Y+34, sr.Max.X-8, sr.Min.Y+58), cCard, func() string { return uptime(s.Uptime) },
		func(d *image.RGBA, r image.Rectangle) {
			u.mVal.DrawRight(d, r.Max.X-4, r.Min.Y+5, uptime(s.Uptime), cText)
		})
	u.add(image.Rect(sr.Min.X+70, sr.Min.Y+62, sr.Max.X-8, sr.Max.Y-8), cCard,
		func() string { return fmt.Sprintf("%.2f %.2f %.2f", s.Load1, s.Load5, s.Load15) },
		func(d *image.RGBA, r image.Rectangle) {
			u.mVal.DrawRight(d, r.Max.X-4, r.Min.Y+5, fmt.Sprintf("%.2f %.2f %.2f", s.Load1, s.Load5, s.Load15), cText)
		})
}

// static draws something that never changes (drawn once, at start).
func (u *UI) static(f func(*image.RGBA)) { f(u.img) }

func (u *UI) add(r image.Rectangle, bg color.RGBA, key func() string, draw func(*image.RGBA, image.Rectangle)) {
	u.widgets = append(u.widgets, &widget{r: r, bg: bg, key: key, draw: draw})
}

// Render redraws the widgets whose content changed and returns their rectangles.
// With force every widget is redrawn.
func (u *UI) Render(force bool, dirty []image.Rectangle) []image.Rectangle {
	for _, w := range u.widgets {
		k := w.key()
		if !force && k == w.last {
			continue
		}
		w.last = k
		sub := u.img.SubImage(w.r).(*image.RGBA) // drawing is clipped to the widget
		fill(sub, w.r, w.bg)
		w.draw(sub, w.r)
		dirty = append(dirty, w.r)
	}
	return dirty
}

// ---------- formatting ----------

func pctOf(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func gb(v uint64, dec int) string { return fmt.Sprintf("%.*f", dec, float64(v)/(1<<30)) }

func rate(v float64) string {
	switch {
	case v >= 1<<20:
		return fmt.Sprintf("%.1f M/s", v/(1<<20))
	case v >= 1<<10:
		return fmt.Sprintf("%.1f K/s", v/(1<<10))
	}
	return fmt.Sprintf("%.0f B/s", v)
}

func uptime(d time.Duration) string {
	m := int(d.Minutes())
	if m >= 24*60 {
		return fmt.Sprintf("%dd %02d:%02d", m/1440, m%1440/60, m%60)
	}
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
