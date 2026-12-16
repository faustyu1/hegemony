// Package world builds a reproducible Voronoi archipelago in map coordinates.
package world

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
)

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Province struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Terrain  string  `json:"terrain"`
	Modifier string  `json:"modifier"`
	Center   Point   `json:"center"`
	Polygon  []Point `json:"polygon"`
}

type Border struct {
	A      int  `json:"a"`
	B      int  `json:"b"`
	River  bool `json:"river"`
	Bridge bool `json:"bridge"`
}

type Map struct {
	Provinces []Province `json:"provinces"`
	Borders   []Border   `json:"borders"`
}

func distance(p, q Point) float64 { return (p.X-q.X)*(p.X-q.X) + (p.Y-q.Y)*(p.Y-q.Y) }

// Bisect the current cell by the line equidistant from the two sites.
func clip(poly []Point, a, b Point) []Point {
	side := func(p Point) float64 { return distance(p, a) - distance(p, b) }
	var out []Point
	last := poly[len(poly)-1]
	d := side(last)
	for _, p := range poly {
		n := side(p)
		if (d > 0) != (n > 0) {
			t := d / (d - n)
			out = append(out, Point{last.X + (p.X-last.X)*t, last.Y + (p.Y-last.Y)*t})
		}
		if n <= 0 {
			out = append(out, p)
		}
		last = p
		d = n
	}
	return out
}

func cell(sites []Point, i int) []Point {
	poly := []Point{{0, 0}, {1600, 0}, {1600, 1200}, {0, 1200}}
	for j, p := range sites {
		if i != j && distance(sites[i], p) < 320*320 {
			poly = clip(poly, sites[i], p)
		}
	}
	return poly
}

func centroid(poly []Point) Point {
	var x, y, area float64
	prev := poly[len(poly)-1]
	for _, p := range poly {
		cross := prev.X*p.Y - prev.Y*p.X
		x += (prev.X + p.X) * cross
		y += (prev.Y + p.Y) * cross
		area += cross
		prev = p
	}
	return Point{x / (3 * area), y / (3 * area)}
}

func Generate(seed uint64) Map {
	r := rand.New(rand.NewPCG(seed, 17))
	var sites []Point
	for y := range 15 {
		for x := range 20 {
			sites = append(sites, Point{(float64(x) + .1 + .8*r.Float64()) * 80, (float64(y) + .1 + .8*r.Float64()) * 80})
		}
	}
	relaxed := make([]Point, len(sites))
	for i := range sites {
		relaxed[i] = centroid(cell(sites, i))
	}
	sites = relaxed
	// Keep the most elevated cells. Separate ridges yield islands and inlets.
	type peak struct {
		index  int
		height float64
	}
	peaks := make([]peak, 0, len(sites))
	for i, p := range sites {
		h := -100.
		for _, v := range [][4]float64{{760, 535, 414, 345}, {430, 405, 240, 235}, {960, 810, 208, 254}, {1320, 460, 150, 253}, {378, 891, 163, 152}, {1180, 200, 98, 93}} {
			h = max(h, 1-math.Pow((p.X-v[0])/v[2], 2)-math.Pow((p.Y-v[1])/v[3], 2))
		}
		peaks = append(peaks, peak{i, h + .47*r.Float64()})
	}
	sort.Slice(peaks, func(i, j int) bool { return peaks[i].height > peaks[j].height })
	ids := map[int]int{}
	for i, s := range peaks[:100] {
		ids[s.index] = i + 1
	}
	var m Map
	roots := []string{"Вел", "Яр", "Бел", "Рад", "Мир", "Злат", "Лад", "Север", "Дол", "Высок"}
	ends := []string{"оград", "енск", "огорье", "омир", "ица", "ово", "одолье", "овск", "ин", "ава"}
	special := r.Perm(100)
	for i, s := range peaks[:100] {
		p := sites[s.index]
		poly := cell(sites, s.index)
		terrain := "plains"
		if r.Float64() < .28 {
			terrain = "hills"
		}
		for k, v := range poly {
			w := poly[(k+1)%len(poly)]
			mid := Point{(v.X + w.X) / 2, (v.Y + w.Y) / 2}
			for j, q := range sites {
				if j == s.index || math.Abs(distance(q, mid)-distance(p, mid)) > 1e-5 {
					continue
				}
				if ids[j] == 0 {
					terrain = "coast"
				} else if ids[j] > i+1 {
					m.Borders = append(m.Borders, Border{i + 1, ids[j], r.Float64() < .12, false})
				}
				break
			}
		}
		mod := "none"
		if special[i] < 30 {
			mod = []string{"chernozem", "ore_ridge", "trade_hub"}[special[i]%3]
		}
		round := func(p Point) Point { return Point{math.Round(p.X*100) / 100, math.Round(p.Y*100) / 100} }
		for j := range poly {
			poly[j] = round(poly[j])
		}
		name := fmt.Sprint(roots[i%10], ends[i/10])
		if i == 0 {
			name = "Велиград"
			terrain = "plains"
			mod = "none"
		}
		m.Provinces = append(m.Provinces, Province{i + 1, name, terrain, mod, round(p), poly})
	}
	return m
}

// Expand preserves every existing cell, road, and id. Reserve the entire
// original rectangle so even jagged new coastlines stay clear of old ports.
func Expand(m Map) Map {
	if len(m.Provinces) != 100 {
		return m
	}
	const count = 460
	r := rand.New(rand.NewPCG(523, 71))
	var sites []Point
	for y := -12; y < 27; y++ {
		for x := -16; x < 36; x++ {
			sites = append(sites, Point{(float64(x) + .08 + .84*r.Float64()) * 80, (float64(y) + .08 + .84*r.Float64()) * 80})
		}
	}
	type candidate struct {
		idx int
		h   float64
	}
	var candidates []candidate
	polys := make([][]Point, len(sites))
	for i, p := range sites {
		if p.X > -145 && p.X < 1745 && p.Y > -145 && p.Y < 1345 {
			continue
		}
		poly := []Point{{p.X - 180, p.Y - 180}, {p.X + 180, p.Y - 180}, {p.X + 180, p.Y + 180}, {p.X - 180, p.Y + 180}}
		for j, q := range sites {
			if i != j && distance(p, q) < 270*270 {
				poly = clip(poly, p, q)
			}
		}
		polys[i] = poly
		h := -100.
		for _, v := range [][4]float64{
			{-670, 380, 415, 800}, {-390, 810, 270, 440}, {-800, 1150, 335, 385},
			{225, -425, 625, 300}, {840, -470, 520, 235}, {-310, -600, 225, 172},
			{1960, -310, 375, 318}, {2215, 10, 394, 380}, {2280, 565, 395, 620}, {2030, 940, 280, 260},
			{1550, 1650, 695, 305}, {2120, 1540, 400, 225}, {781, 1750, 280, 195},
			{-10, 1650, 345, 222}, {-477, 1760, 180, 136},
		} {
			h = max(h, 1-math.Pow((p.X-v[0])/v[2], 2)-math.Pow((p.Y-v[1])/v[3], 2))
		}
		h += .17*math.Sin(p.X/84+p.Y/150) + .16*math.Cos(p.Y/71-p.X/130) + .42*r.Float64()
		candidates = append(candidates, candidate{i, h})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].h > candidates[j].h })
	ids := map[int]int{}
	for i, c := range candidates[:count] {
		ids[c.idx] = 101 + i
	}
	mods := r.Perm(count)
	roots := []string{"Ясен", "Ольх", "Сокол", "Лун", "Берёз", "Кедр", "Рябин", "Сосн", "Озер", "Ветр", "Волн", "Ворон", "Реч", "Камен", "Рос", "Снеж", "Каштан", "Ильм", "Лис", "Лип", "Руд", "Дуб", "Бор"}
	ends := []string{"ово", "ин", "ский мыс", "овск", "ицы", "овье", "оград", "ское", "ец", "ино", "ская бухта", "огорье", "инск", "овка", "ская коса", "ский лес", "ская долина", "ов берег", "ская падь", "ские ключи"}
	round := func(p Point) Point { return Point{math.Round(p.X*100) / 100, math.Round(p.Y*100) / 100} }
	for i, c := range candidates[:count] {
		p := sites[c.idx]
		poly := polys[c.idx]
		terrain := "plains"
		if r.Float64() < .28 {
			terrain = "hills"
		}
		for k, v := range poly {
			w := poly[(k+1)%len(poly)]
			mid := Point{(v.X + w.X) / 2, (v.Y + w.Y) / 2}
			for j, q := range sites {
				if j == c.idx || math.Abs(distance(q, mid)-distance(p, mid)) > 1e-5 {
					continue
				}
				if ids[j] == 0 {
					terrain = "coast"
				} else if ids[j] > ids[c.idx] {
					m.Borders = append(m.Borders, Border{ids[c.idx], ids[j], r.Float64() < .09, false})
				}
				break
			}
		}
		mod := "none"
		if mods[i] < 138 {
			mod = []string{"chernozem", "ore_ridge", "trade_hub"}[mods[i]%3]
		}
		center := round(centroid(poly))
		for j := range poly {
			poly[j] = round(poly[j])
		}
		m.Provinces = append(m.Provinces, Province{101 + i, roots[i%len(roots)] + ends[i/len(roots)], terrain, mod, center, poly})
	}
	return m
}
