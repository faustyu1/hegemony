package domain

type Offer struct {
	Building string `json:"building"`
	Cost     int64  `json:"cost"`
	Blocked  string `json:"blocked,omitempty"`
}

func (p Land) count(kind string) int64 {
	var n int64
	for _, b := range p.Buildings {
		if b == kind {
			n++
		}
	}
	return n
}

// Offers is the same catalogue used for both display and command validation.
func (p Land) Offers(gold int64, e Effects) []Offer {
	slots := 4
	if e.Economy >= 4 {
		slots++
	}
	offers := []Offer{{"bank", 20000, ""}, {"farm", 30000, ""}, {"factory", 35000, ""}, {"house", 25000, ""}, {"barracks", 35000, ""}, {"port", 40000, ""}, {"air_defense", 45000, ""}}
	for i := range offers {
		o := &offers[i]
		if o.Building != "house" {
			o.Cost = product(o.Cost, factor(p.Terrain == "hills", 120), factor(e.Economy >= 2, 85))
		}
		n := p.count(o.Building)
		switch {
		case o.Building == "port" && p.Terrain != "coast":
			o.Blocked = "terrain"
		case o.Building == "air_defense" && e.Military < 3:
			o.Blocked = "technology"
		case len(p.Buildings) >= slots:
			o.Blocked = "full"
		case o.Building == "bank" && n >= 2 || (o.Building == "port" || o.Building == "air_defense") && n >= 1:
			o.Blocked = "limit"
		case gold < o.Cost:
			o.Blocked = "funds"
		}
	}
	return offers
}

func (e Effects) CanRecruitTank() bool { return e.Economy >= 3 && e.Military >= 2 }
