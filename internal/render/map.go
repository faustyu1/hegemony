// Package render renders public maps. Its input deliberately has no private army fields.
package render

import (
	"bytes"
	"fmt"
	"github.com/fogleman/gg"
	"hegemony/internal/world"
	"math"
)

type Mark struct {
	Color, Colony, RuinColor string
	Capital, Radiation, Port bool
}

func PNG(m world.Map, marks map[int]Mark) ([]byte, error) {
	if len(m.Provinces) == 0 {
		return nil, fmt.Errorf("empty map")
	}
	const w = 1920
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range m.Provinces {
		for _, v := range p.Polygon {
			x0 = min(x0, v.X)
			y0 = min(y0, v.Y)
			x1 = max(x1, v.X)
			y1 = max(y1, v.Y)
		}
	}
	scale := (w - 96) / (x1 - x0)
	c := gg.NewContext(w, int((y1-y0)*scale)+96)
	c.SetHexColor("#144654")
	c.Clear()
	c.Translate(48, 48)
	c.Scale(scale, scale)
	c.Translate(-x0, -y0)
	type segment struct{ p, q world.Point }
	borders := map[segment][]int{}
	for _, p := range m.Provinces {
		mark := marks[p.ID]
		for i, a := range p.Polygon {
			b := p.Polygon[(i+1)%len(p.Polygon)]
			if i == 0 {
				c.MoveTo(a.X, a.Y)
			} else {
				c.LineTo(a.X, a.Y)
			}
			if a.X > b.X || a.X == b.X && a.Y > b.Y {
				a, b = b, a
			}
			s := segment{a, b}
			borders[s] = append(borders[s], p.ID)
		}
		c.ClosePath()
		color := mark.Color
		if mark.RuinColor != "" {
			color = "#a4aaa2"
		}
		if color == "" {
			switch {
			case p.Terrain == "hills":
				color = "#bdbb95"
			case p.Modifier == "chernozem":
				color = "#daca83"
			default:
				color = []string{"#a7c39a", "#b7cb98", "#aec797"}[p.ID%3]
			}
		}
		c.SetHexColor(color)
		c.FillPreserve()
		c.SetHexColor("#496454")
		c.SetLineWidth(1.6)
		c.StrokePreserve()
		if mark.Colony != "" || mark.Radiation {
			c.Push()
			c.Clip()
			if mark.Radiation {
				c.SetHexColor("#684366")
			} else {
				c.SetHexColor(mark.Colony)
			}
			c.SetLineWidth(4)
			for i := -240.; i <= 240; i += 14 {
				c.DrawLine(p.Center.X+i-140, p.Center.Y-140, p.Center.X+i+140, p.Center.Y+140)
			}
			c.Stroke()
			c.Pop()
		}
		c.ClearPath()
	}
	rivers := map[[2]int]bool{}
	for _, b := range m.Borders {
		if b.River {
			rivers[[2]int{b.A, b.B}] = b.Bridge
		}
	}
	for _, p := range m.Provinces {
		for i, a := range p.Polygon {
			b := p.Polygon[(i+1)%len(p.Polygon)]
			if a.X > b.X || a.X == b.X && a.Y > b.Y {
				a, b = b, a
			}
			ids := borders[segment{a, b}]
			if ids[0] == p.ID && (len(ids) == 2 && marks[ids[0]].Color != marks[ids[1]].Color || len(ids) == 1 && marks[p.ID].Color != "") {
				c.SetHexColor("#173636")
				c.SetLineWidth(4.6)
				c.DrawLine(a.X, a.Y, b.X, b.Y)
				c.Stroke()
			}
			if len(ids) != 2 || ids[0] != p.ID {
				continue
			}
			bridge, river := rivers[[2]int{ids[0], ids[1]}]
			if river {
				c.SetHexColor("#368997")
				c.SetLineWidth(4)
				c.DrawLine(a.X, a.Y, b.X, b.Y)
				c.Stroke()
			}
			if bridge {
				c.SetHexColor("#714829")
				x, y := (a.X+b.X)/2, (a.Y+b.Y)/2
				c.Push()
				c.Translate(x, y)
				c.Rotate(math.Atan2(b.Y-a.Y, b.X-a.X))
				c.DrawRectangle(-6, -11, 12, 22)
				c.Fill()
				c.SetHexColor("#ffdd90")
				for j := -8.; j <= 8; j += 4 {
					c.DrawRectangle(-5, j-1, 10, 2.5)
					c.Fill()
				}
				c.Pop()
			}
		}
		if marks[p.ID].Port {
			x, y := p.Center.X-23, p.Center.Y
			c.SetHexColor("#113c49")
			c.DrawCircle(x, y, 10)
			c.Fill()
			c.SetHexColor("#fff3cd")
			c.SetLineWidth(1.8)
			c.DrawLine(x, y-6, x, y+5)
			c.DrawLine(x-3, y-3, x+3, y-3)
			c.DrawArc(x, y, 5, 0, math.Pi)
			c.Stroke()
		}
		if flag := marks[p.ID].RuinColor; flag != "" {
			c.Push()
			c.Translate(p.Center.X, p.Center.Y)
			c.SetHexColor("#243e43")
			c.DrawRectangle(-12, -7, 8, 17)
			c.DrawRectangle(-5, 3, 14, 7)
			c.DrawRectangle(6, -2, 6, 12)
			c.DrawRectangle(-9, -17, 2, 12)
			c.Fill()
			c.SetHexColor(flag)
			c.MoveTo(-7, -17)
			c.LineTo(7, -17)
			c.LineTo(2, -13)
			c.LineTo(7, -10)
			c.LineTo(-7, -10)
			c.ClosePath()
			c.FillPreserve()
			c.SetHexColor("#fff6ce")
			c.SetLineWidth(1)
			c.Stroke()
			c.Pop()
		} else if !marks[p.ID].Capital && !marks[p.ID].Radiation && p.Modifier != "none" {
			resource(c, p)
		}
		if marks[p.ID].Capital {
			x, y := p.Center.X, p.Center.Y
			c.SetHexColor("#103443")
			c.DrawCircle(x, y, 18)
			c.FillPreserve()
			c.SetHexColor("#ffde81")
			c.SetLineWidth(2)
			c.Stroke()
			for _, v := range [][2]float64{{-11, -7}, {-5, -2}, {0, -10}, {5, -2}, {11, -7}, {8, 6}, {-8, 6}} {
				c.LineTo(x+v[0], y+v[1])
			}
			c.ClosePath()
			c.Fill()
		}
	}
	var buf bytes.Buffer
	err := c.EncodePNG(&buf)
	return buf.Bytes(), err
}

func resource(c *gg.Context, p world.Province) {
	c.Push()
	defer c.Pop()
	c.Translate(p.Center.X, p.Center.Y)
	c.SetLineWidth(1.6)
	switch p.Modifier {
	case "ore_ridge":
		c.MoveTo(-13, 8)
		c.LineTo(0, -11)
		c.LineTo(13, 8)
		c.ClosePath()
		c.SetHexColor("#788378")
		c.FillPreserve()
		c.SetHexColor("#40544e")
		c.Stroke()
		c.MoveTo(-5, -2)
		c.LineTo(0, -10)
		c.LineTo(5, -2)
		c.LineTo(1, -4)
		c.LineTo(-1, -1)
		c.SetHexColor("#ffffdc")
		c.Fill()
	case "trade_hub", "grand_hub":
		c.MoveTo(0, -11)
		c.LineTo(10, 0)
		c.LineTo(0, 11)
		c.LineTo(-10, 0)
		c.ClosePath()
		c.SetHexColor("#f8c963")
		c.FillPreserve()
		c.SetHexColor("#79512e")
		c.Stroke()
		c.MoveTo(-9, 0)
		c.LineTo(9, 0)
		c.LineTo(0, 10)
		c.SetHexColor("#b98035")
		c.Fill()
	case "chernozem":
		c.SetHexColor("#91662e")
		c.DrawLine(0, 10, 0, -10)
		for y := -9.; y < 6; y += 5 {
			c.DrawLine(-6, y, 0, y+4)
			c.DrawLine(6, y, 0, y+4)
		}
		c.Stroke()
	}
}
