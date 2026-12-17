package world

import (
	"container/heap"
	"math"
	"math/rand/v2"
	"sort"
)

// Config controls procedural map generation for a room.
type Config struct {
	Seed       uint64 `json:"seed"`
	Provinces  int    `json:"provinces"`  // 24..400
	WaterMode  string `json:"waterMode"`  // landlocked | continent | archipelago | islands
	Islandness int    `json:"islandness"` // 0..100
	Rivers     int    `json:"rivers"`     // 0..100
	Hills      int    `json:"hills"`      // 0..100
}

// Stats summarizes a generated map for lobby previews.
type Stats struct {
	Provinces int `json:"provinces"`
	Islands   int `json:"islands"`
	Coast     int `json:"coast"`
	Hills     int `json:"hills"`
	Plains    int `json:"plains"`
	Rivers    int `json:"rivers"`
	Special   int `json:"special"`
	GrandHubs int `json:"grandHubs,omitempty"`
}

func DefaultConfig() Config {
	return Config{
		Seed:       42,
		Provinces:  100,
		WaterMode:  "archipelago",
		Islandness: 45,
		Rivers:     35,
		Hills:      40,
	}
}

func (c Config) Normalized() Config {
	if c.Provinces == 0 {
		c.Provinces = 100
	}
	c.Provinces = max(24, min(400, c.Provinces))
	switch c.WaterMode {
	case "landlocked", "continent", "archipelago", "islands":
	default:
		c.WaterMode = "archipelago"
	}
	c.Islandness = max(0, min(100, c.Islandness))
	c.Rivers = max(0, min(100, c.Rivers))
	c.Hills = max(0, min(100, c.Hills))
	return c
}

type heightItem struct {
	idx int
	h   float64
}

type heightHeap []heightItem

func (h heightHeap) Len() int           { return len(h) }
func (h heightHeap) Less(i, j int) bool { return h[i].h > h[j].h }
func (h heightHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *heightHeap) Push(x any)        { *h = append(*h, x.(heightItem)) }
func (h *heightHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// GenerateWithConfig builds a deterministic Voronoi map according to cfg.
func GenerateWithConfig(cfg Config) (Map, Stats) {
	cfg = cfg.Normalized()
	seed := cfg.Seed
	if seed == 0 {
		seed = 42
	}
	r := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))

	// Determine total grid cells so landmasses have natural coastlines and spacing.
	ratio := 2.6
	switch cfg.WaterMode {
	case "landlocked":
		ratio = 1.45
	case "continent":
		ratio = 2.1 + float64(cfg.Islandness)*0.008
	case "archipelago":
		ratio = 2.6 + float64(cfg.Islandness)*0.015
	case "islands":
		ratio = 3.2 + float64(cfg.Islandness)*0.02
	}
	totalTarget := max(cfg.Provinces+16, int(math.Ceil(float64(cfg.Provinces)*ratio)))
	cols := max(6, int(math.Ceil(math.Sqrt(float64(totalTarget)*4.0/3.0))))
	rows := max(5, int(math.Ceil(float64(totalTarget)/float64(cols))))
	const step = 80.0
	width := float64(cols) * step
	height := float64(rows) * step

	nSites := cols * rows
	sites := make([]Point, nSites)
	for y := range rows {
		for x := range cols {
			sites[y*cols+x] = Point{
				X: (float64(x) + 0.12 + 0.76*r.Float64()) * step,
				Y: (float64(y) + 0.12 + 0.76*r.Float64()) * step,
			}
		}
	}

	clipGrid := func(idx int, pts []Point) []Point {
		gx, gy := idx%cols, idx/cols
		poly := []Point{{0, 0}, {width, 0}, {width, height}, {0, height}}
		a := pts[idx]
		for dy := -2; dy <= 2; dy++ {
			ny := gy + dy
			if ny < 0 || ny >= rows {
				continue
			}
			for dx := -2; dx <= 2; dx++ {
				nx := gx + dx
				if nx < 0 || nx >= cols || (dx == 0 && dy == 0) {
					continue
				}
				j := ny*cols + nx
				poly = clip(poly, a, pts[j])
				if len(poly) < 3 {
					return poly
				}
			}
		}
		return poly
	}

	// One Lloyd relaxation pass for balanced Voronoi polygons.
	relaxed := make([]Point, nSites)
	for i := range nSites {
		poly := clipGrid(i, sites)
		if len(poly) >= 3 {
			c := centroid(poly)
			c.X = max(4, min(width-4, c.X))
			c.Y = max(4, min(height-4, c.Y))
			relaxed[i] = c
		} else {
			relaxed[i] = sites[i]
		}
	}
	sites = relaxed

	// Compute final polygons and Voronoi neighbor graph.
	polys := make([][]Point, nSites)
	adj := make([][]int, nSites)
	for i := range nSites {
		polys[i] = clipGrid(i, sites)
	}
	for i := range nSites {
		gx, gy := i%cols, i/cols
		poly := polys[i]
		p := sites[i]
		seen := make(map[int]bool, 8)
		for k, v := range poly {
			w := poly[(k+1)%len(poly)]
			mid := Point{(v.X + w.X) / 2, (v.Y + w.Y) / 2}
			for dy := -2; dy <= 2; dy++ {
				ny := gy + dy
				if ny < 0 || ny >= rows {
					continue
				}
				for dx := -2; dx <= 2; dx++ {
					nx := gx + dx
					if nx < 0 || nx >= cols || (dx == 0 && dy == 0) {
						continue
					}
					j := ny*cols + nx
					if !seen[j] && math.Abs(distance(sites[j], mid)-distance(p, mid)) < 1e-4 {
						seen[j] = true
						adj[i] = append(adj[i], j)
					}
				}
			}
		}
	}

	// Build elevation field based on WaterMode & Islandness.
	type ridge struct {
		cx, cy, rx, ry, weight float64
	}
	var ridges []ridge
	switch cfg.WaterMode {
	case "landlocked":
		ridges = append(ridges, ridge{width * 0.5, height * 0.5, width * 0.44, height * 0.44, 1.0})
	case "continent":
		ridges = append(ridges,
			ridge{width * (0.45 + 0.1*r.Float64()), height * (0.45 + 0.1*r.Float64()), width * 0.34, height * 0.33, 1.0},
			ridge{width * (0.28 + 0.44*r.Float64()), height * (0.28 + 0.44*r.Float64()), width * 0.22, height * 0.22, 0.78},
		)
		if cfg.Islandness >= 40 {
			extra := 1 + (cfg.Islandness-40)/30
			for range extra {
				ridges = append(ridges, ridge{
					cx:     width * (0.14 + 0.72*r.Float64()),
					cy:     height * (0.14 + 0.72*r.Float64()),
					rx:     width * (0.09 + 0.05*r.Float64()),
					ry:     height * (0.09 + 0.05*r.Float64()),
					weight: 0.75,
				})
			}
		}
	case "archipelago":
		count := 3 + cfg.Islandness/18 // 3..8 islands
		for k := range count {
			ang := (2*math.Pi*float64(k))/float64(count) + r.Float64()*0.6
			rad := 0.22 + 0.17*r.Float64()
			if k == 0 {
				rad = 0.08 * r.Float64()
			}
			cx := width * (0.5 + rad*math.Cos(ang))
			cy := height * (0.5 + rad*math.Sin(ang))
			scale := 0.22 - float64(count)*0.012
			if k == 0 {
				scale *= 1.18
			}
			ridges = append(ridges, ridge{
				cx:     cx,
				cy:     cy,
				rx:     width * max(0.08, scale*(0.8+0.4*r.Float64())),
				ry:     height * max(0.08, scale*(0.8+0.4*r.Float64())),
				weight: 0.85 + 0.25*r.Float64(),
			})
		}
	case "islands":
		count := 6 + cfg.Islandness/10 // 6..16 islands
		for k := range count {
			ang := (2*math.Pi*float64(k))/float64(count) + r.Float64()*0.5
			rad := 0.14 + 0.28*math.Sqrt(r.Float64())
			cx := width * (0.5 + rad*math.Cos(ang))
			cy := height * (0.5 + rad*math.Sin(ang))
			scale := max(0.06, 0.14-float64(count)*0.004)
			ridges = append(ridges, ridge{
				cx:     cx,
				cy:     cy,
				rx:     width * scale * (0.75 + 0.5*r.Float64()),
				ry:     height * scale * (0.75 + 0.5*r.Float64()),
				weight: 0.78 + 0.35*r.Float64(),
			})
		}
	}

	phaseA := r.Float64() * 6.28
	phaseB := r.Float64() * 6.28
	heights := make([]float64, nSites)
	for i, p := range sites {
		h := -100.0
		for _, rg := range ridges {
			dx := (p.X - rg.cx) / rg.rx
			dy := (p.Y - rg.cy) / rg.ry
			v := rg.weight * (1.0 - dx*dx - dy*dy)
			if v > h {
				h = v
			}
		}
		// Keep a margin away from the outer bounding box so cells don't look flat-clipped.
		gx, gy := i%cols, i/cols
		if cfg.WaterMode != "landlocked" && (gx == 0 || gy == 0 || gx == cols-1 || gy == rows-1) {
			h -= 2.5
		}
		wobble := 0.14*math.Sin(p.X/(step*1.6)+phaseA) + 0.14*math.Cos(p.Y/(step*1.5)+phaseB)
		noise := 0.30 * r.Float64()
		if cfg.WaterMode == "landlocked" {
			noise = 0.16 * r.Float64()
		}
		heights[i] = h + wobble + noise
	}

	// Pick exactly cfg.Provinces land cells.
	selected := make([]int, 0, cfg.Provinces)
	if cfg.WaterMode == "landlocked" {
		// Priority-queue flood fill from the highest central cell guarantees 1 connected landmass.
		start := 0
		for i := range nSites {
			if heights[i] > heights[start] {
				start = i
			}
		}
		visited := make([]bool, nSites)
		pq := &heightHeap{{idx: start, h: heights[start]}}
		heap.Init(pq)
		visited[start] = true
		for pq.Len() > 0 && len(selected) < cfg.Provinces {
			cur := heap.Pop(pq).(heightItem)
			selected = append(selected, cur.idx)
			for _, nb := range adj[cur.idx] {
				if !visited[nb] {
					visited[nb] = true
					heap.Push(pq, heightItem{idx: nb, h: heights[nb]})
				}
			}
		}
	} else {
		order := make([]heightItem, nSites)
		for i := range nSites {
			order[i] = heightItem{idx: i, h: heights[i]}
		}
		sort.Slice(order, func(i, j int) bool { return order[i].h > order[j].h })
		for i := range cfg.Provinces {
			selected = append(selected, order[i].idx)
		}
	}

	ids := make(map[int]int, len(selected))
	for i, siteIdx := range selected {
		ids[siteIdx] = i + 1
	}

	// Compute connected components (islands count).
	compSeen := make([]bool, len(selected)+1)
	islands := 0
	for i := range selected {
		id := i + 1
		if compSeen[id] {
			continue
		}
		islands++
		queue := []int{selected[i]}
		compSeen[id] = true
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			for _, nb := range adj[u] {
				nid := ids[nb]
				if nid > 0 && !compSeen[nid] {
					compSeen[nid] = true
					queue = append(queue, nb)
				}
			}
		}
	}

	roots := []string{
		"Вел", "Яр", "Бел", "Рад", "Мир", "Злат", "Лад", "Север", "Дол", "Высок",
		"Ясен", "Ольх", "Сокол", "Лун", "Берёз", "Кедр", "Рябин", "Сосн", "Озер", "Ветр",
		"Волн", "Ворон", "Реч", "Камен", "Рос", "Снеж", "Каштан", "Ильм", "Лис", "Лип",
		"Руд", "Дуб", "Бор", "Свет", "Красн", "Тих", "Зар", "Хвой", "Горн", "Степ",
	}
	ends := []string{
		"оград", "енск", "огорье", "омир", "ица", "ово", "одолье", "овск", "ин", "ава",
		"ино", "ец", "инск", "овка", "ское", "овье", "ицы", "ский мыс", "ская бухта", "ская долина",
	}

	hillProb := 0.08 + 0.40*(float64(cfg.Hills)/100.0)
	riverProb := 0.24 * (float64(cfg.Rivers) / 100.0)
	specialCount := (len(selected) * 30) / 100
	specialPerm := r.Perm(len(selected))
	round := func(p Point) Point { return Point{math.Round(p.X*100) / 100, math.Round(p.Y*100) / 100} }

	var m Map
	stats := Stats{Provinces: len(selected), Islands: islands}
	m.Provinces = make([]Province, 0, len(selected))

	for i, siteIdx := range selected {
		id := i + 1
		poly := make([]Point, len(polys[siteIdx]))
		for j, pt := range polys[siteIdx] {
			poly[j] = round(pt)
		}
		center := round(sites[siteIdx])
		terrain := "plains"
		if r.Float64() < hillProb {
			terrain = "hills"
		}
		isCoast := false
		if cfg.WaterMode != "landlocked" {
			gx, gy := siteIdx%cols, siteIdx/cols
			if gx == 0 || gy == 0 || gx == cols-1 || gy == rows-1 {
				isCoast = true
			}
			for _, nb := range adj[siteIdx] {
				if ids[nb] == 0 {
					isCoast = true
				} else if ids[nb] > id {
					isRiver := r.Float64() < riverProb
					m.Borders = append(m.Borders, Border{A: id, B: ids[nb], River: isRiver, Bridge: false})
					if isRiver {
						stats.Rivers++
					}
				}
			}
		} else {
			for _, nb := range adj[siteIdx] {
				if ids[nb] > id {
					isRiver := r.Float64() < riverProb
					m.Borders = append(m.Borders, Border{A: id, B: ids[nb], River: isRiver, Bridge: false})
					if isRiver {
						stats.Rivers++
					}
				}
			}
		}
		if isCoast {
			terrain = "coast"
		}

		mod := "none"
		if specialPerm[i] < specialCount {
			mod = []string{"chernozem", "ore_ridge", "trade_hub"}[specialPerm[i]%3]
			stats.Special++
		}
		switch terrain {
		case "coast":
			stats.Coast++
		case "hills":
			stats.Hills++
		default:
			stats.Plains++
		}

		name := roots[i%len(roots)] + ends[(i/len(roots))%len(ends)]
		if i == 0 {
			name = "Велиград"
		}
		m.Provinces = append(m.Provinces, Province{
			ID:       id,
			Name:     name,
			Terrain:  terrain,
			Modifier: mod,
			Center:   center,
			Polygon:  poly,
		})
	}

	// Place 1–3 Grand Hubs ("Великие узлы") near the center as strategic points of interest.
	hubTarget := 1
	if len(m.Provinces) >= 150 {
		hubTarget = 3
	} else if len(m.Provinces) >= 60 {
		hubTarget = 2
	}
	var sumX, sumY float64
	for _, p := range m.Provinces {
		sumX += p.Center.X
		sumY += p.Center.Y
	}
	cx, cy := sumX/float64(len(m.Provinces)), sumY/float64(len(m.Provinces))
	deg := make([]int, len(m.Provinces)+1)
	for _, b := range m.Borders {
		deg[b.A]++
		deg[b.B]++
	}
	cands := make([]int, len(m.Provinces))
	for i := range cands {
		cands[i] = i
	}
	sort.Slice(cands, func(i, j int) bool {
		pi, pj := m.Provinces[cands[i]], m.Provinces[cands[j]]
		di := math.Hypot(pi.Center.X-cx, pi.Center.Y-cy)
		dj := math.Hypot(pj.Center.X-cx, pj.Center.Y-cy)
		if (deg[pi.ID] >= 3) != (deg[pj.ID] >= 3) {
			return deg[pi.ID] >= 3
		}
		return di < dj
	})
	chosen := make([]int, 0, hubTarget)
	for _, idx := range cands {
		if len(chosen) >= hubTarget {
			break
		}
		pi := m.Provinces[idx]
		tooClose := false
		for _, prev := range chosen {
			pp := m.Provinces[prev]
			if math.Hypot(pi.Center.X-pp.Center.X, pi.Center.Y-pp.Center.Y) < 180 {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		chosen = append(chosen, idx)
	}
	for _, idx := range chosen {
		if m.Provinces[idx].Modifier == "none" {
			stats.Special++
		}
		m.Provinces[idx].Modifier = "grand_hub"
		stats.GrandHubs++
	}

	return m, stats
}
