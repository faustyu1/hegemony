// Package domain uses hundredths for balances, rates and happiness.
package domain

type Country struct {
	HungerDays  int     `json:"hungerDays"`
	IdleDays    int     `json:"idleDays"`
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Color       string  `json:"color"`
	Flag        string  `json:"flag"`
	CapitalID   int     `json:"capitalId"`
	Gold        int64   `json:"gold"`
	Food        int64   `json:"food"`
	Industry    int64   `json:"industry"`
	Happiness   int64   `json:"happiness"`
	TaxRate     int64   `json:"taxRate"`
	BordersOpen bool    `json:"bordersOpen"`
	Quarantine  int     `json:"quarantine"`
	Report      *Report `json:"report,omitempty"`
}

type Land struct {
	ID              int      `json:"id"`
	Terrain         string   `json:"terrain"`
	Modifier        string   `json:"modifier"`
	Population      int64    `json:"population,omitempty"`
	Soldiers        int64    `json:"soldiers,omitempty"`
	Buildings       []string `json:"buildings,omitempty"`
	Growth          int64    `json:"-"`
	Tanks, Cruisers int64    `json:"-"`
}

type Effects struct {
	Abandoned                                      bool
	Ruler, Economist                               bool
	ActiveOthers                                   int64
	Economy, Military, State                       int
	Routes                                         int64
	Drought, Boom, Winter, Sick                    bool
	AwaySoldiers, AwayTanks, AwayCruisers, Subsidy int64
}

type Report struct {
	LostPeople    int64 `json:"lostPeople,omitempty"`
	BuildingLost  bool  `json:"buildingLost,omitempty"`
	Trade         int64 `json:"trade"`
	Tick          int64 `json:"tick"`
	GoldDelta     int64 `json:"goldDelta"`
	FoodDelta     int64 `json:"foodDelta"`
	IndustryDelta int64 `json:"industryDelta"`
	Tax           int64 `json:"tax"`
	Banks         int64 `json:"banks"`
	Coop          int64 `json:"coop"`
	Maintenance   int64 `json:"maintenance"`
	Starving      bool  `json:"starving"`
	Shortage      bool  `json:"shortage"`
}

func factor(enabled bool, percent int64) int64 {
	if enabled {
		return percent
	}
	return 100
}

func product(base int64, factors ...int64) int64 {
	divisor := int64(1)
	for _, f := range factors {
		base *= f
		divisor *= 100
	}
	return (base + divisor/2) / divisor
}

func (e Effects) Penalty(lands int) int64 {
	limit := 6 + [5]int{0, 2, 4, 7, 9}[e.State]
	if e.Ruler {
		limit++
	}
	return int64(min(60, max(0, lands-limit)*3))
}

func TaxPenalty(rate int64) int64 {
	// Half percentage points are rounded only after summing the two brackets.
	return (min(1500, max(0, rate-1500)) + 3*max(0, rate-3000) + 1) / 2
}

// Advance updates all provinces together, using the pre-growth population.
func Advance(tick int64, c *Country, lands []Land, e Effects) {
	before := *c
	r := &Report{Tick: tick, Coop: e.ActiveOthers * 1500}
	pen := e.Penalty(len(lands))
	efficiency := 100 - pen
	farmEfficiency := 100 - pen/2
	crisis := factor(c.Happiness < 3500, 75)
	minister := factor(e.Economist, 110)
	boom := factor(e.Boom, 125)
	var population, happiness int64
	infantry := e.AwaySoldiers
	c.Industry -= (800*e.AwayTanks + 1200*e.AwayCruisers) * factor(e.Winter, 200) / 100
	for _, p := range lands {
		population += p.Population
		infantry += p.Soldiers
		c.Industry -= (800*p.Tanks + 1200*p.Cruisers) * factor(e.Winter, 200) / 100
		for _, kind := range p.Buildings {
			switch kind {
			case "bank":
				base := int64(2500)
				if e.Economy >= 2 {
					base += 500
				}
				r.Banks += product(base, factor(p.Modifier == "trade_hub", 130), factor(p.Modifier == "grand_hub", 125), minister, boom, efficiency)
			case "farm":
				c.Food += product(3500, factor(p.Terrain == "plains", 115), factor(p.Modifier == "chernozem", 140), factor(e.Economy >= 1, 115), crisis, factor(e.Drought, 70), farmEfficiency)
			case "factory":
				c.Industry += product(2000, factor(p.Modifier == "ore_ridge", 140), factor(e.Economy >= 3, 120), minister, crisis, efficiency)
				r.Maintenance += 500
			case "house":
				happiness += 400
			case "barracks":
				r.Maintenance += 500
			case "air_defense":
				c.Industry -= 500
			}
		}
	}
	c.Food -= (population*3+9)/10*100 + infantry*300
	if c.Food < 0 {
		r.Starving = true
		c.Food = 0
		happiness -= 1200
		for i := range lands {
			lands[i].Soldiers = lands[i].Soldiers * 85 / 100
		}
	}
	if c.Industry < 0 {
		r.Shortage = true
		c.Industry = 0
	}
	if !c.BordersOpen {
		happiness -= 400
	}
	c.Happiness = min(10000, max(0, c.Happiness+happiness-TaxPenalty(c.TaxRate)))
	// tax = population * 10 * rate/10000 * (0.5 + H/10000) * efficiency/100
	r.Tax = (population*c.TaxRate*(5000+c.Happiness)*efficiency + 5000000) / 10000000
	r.Trade = product(3000*e.Routes, boom)
	r.Maintenance -= e.Subsidy
	c.Gold = max(0, c.Gold+r.Tax+r.Banks+r.Coop+r.Trade-r.Maintenance)
	if c.Happiness >= 6000 && !r.Starving && !e.Sick && !e.Abandoned {
		for i := range lands {
			p := &lands[i]
			if p.Population >= 25+15*p.count("house") {
				continue
			}
			p.Growth += factor(p.Modifier == "ore_ridge", 85)
			p.Population += p.Growth / 100
			p.Growth %= 100
		}
	}
	c.HungerDays, c.IdleDays = 0, 0
	if len(lands) > 0 {
		if r.Starving {
			c.HungerDays = before.HungerDays + 1
		}
		if e.Abandoned {
			c.IdleDays = before.IdleDays + 1
		}
		days := max(c.HungerDays, c.IdleDays)
		if days >= 4 {
			divisor := int64(10)
			if days >= 7 {
				divisor = 5
			}
			for i := range lands {
				p := &lands[i]
				loss := (p.Population + divisor - 1) / divisor
				if days < 10 && p.Population > 0 {
					loss = min(loss, p.Population-1)
				}
				p.Population -= loss
				r.LostPeople += loss
			}
		}
	}
	c.Quarantine = max(0, c.Quarantine-1)
	r.GoldDelta = c.Gold - before.Gold
	r.FoodDelta = c.Food - before.Food
	r.IndustryDelta = c.Industry - before.Industry
	c.Report = r
}
