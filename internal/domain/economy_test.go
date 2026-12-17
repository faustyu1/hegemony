package domain

import "testing"

func start() (Country, []Land) {
	return Country{Gold: 40000, Food: 12000, Industry: 4000, Happiness: 8000, TaxRate: 1500, BordersOpen: true, Quarantine: 4}, []Land{{Population: 12, Soldiers: 2, Terrain: "plains", Buildings: []string{"bank"}}}
}
func TestStart(t *testing.T) {
	c, l := start()
	Advance(1, &c, l, Effects{Ruler: true})
	if c.Gold != 44840 || c.Food != 11000 || c.Industry != 4000 || c.Quarantine != 3 || l[0].Population != 13 || c.Report.Tax != 2340 {
		t.Fatal(c, *c.Report, l)
	}
	c, l = start()
	Advance(1, &c, l, Effects{Ruler: true, Economist: true, ActiveOthers: 3})
	if c.Gold != 49590 {
		t.Fatal(c.Gold)
	}
	c, l = start()
	c.Gold = 20000
	l[0].Buildings = append(l[0].Buildings, "bank")
	for i := range 8 {
		Advance(int64(i+1), &c, l, Effects{Ruler: true})
	}
	if c.Gold != 84180 || c.Happiness != 8000 || l[0].Population != 20 {
		t.Fatal(c, l)
	}
}
func TestBoundaries(t *testing.T) {
	for rate, want := range map[int64]int64{0: 0, 1500: 0, 1600: 50, 3000: 750, 3100: 900, 5000: 3750} {
		if TaxPenalty(rate) != want {
			t.Fatal(rate)
		}
	}
	c, l := start()
	c.TaxRate = 5000
	l[0].Buildings = []string{"house"}
	for i, want := range []int64{4650, 1300, 0} {
		Advance(int64(i+1), &c, l, Effects{})
		if c.Happiness != want {
			t.Fatal(c)
		}
	}
	for _, food := range []int64{999, 1000} {
		c, l = start()
		c.Food = food
		Advance(1, &c, l, Effects{})
		if c.Report.Starving != (food == 999) || c.Food != 0 || l[0].Soldiers != food/1000+1 {
			t.Fatal(c, l)
		}
	}
}
func TestProduction(t *testing.T) {
	e := Effects{Ruler: true}
	if e.Penalty(7) != 0 || e.Penalty(20) != 39 || e.Penalty(30) != 60 {
		t.Fatal("penalty")
	}
	c, l := start()
	l[0].Modifier = "chernozem"
	l[0].Buildings = []string{"factory", "farm"}
	l = append(l, make([]Land, 19)...)
	Advance(1, &c, l, e)
	if c.Industry != 5220 || c.Food != 15564 || c.Report.Tax != 1427 {
		t.Fatal(c, *c.Report)
	}
	for _, x := range []Effects{{Economy: 3}, {Military: 2}, {Economy: 3, Military: 2}} {
		if x.CanRecruitTank() != (x.Economy == 3 && x.Military == 2) {
			t.Fatal(x)
		}
	}
}

// Compare production, growth and the tax crisis without random world events.
func TestSeasonBalance(t *testing.T) {
	for _, name := range []string{"solo", "team", "tax", "expansion"} {
		t.Run(name, func(t *testing.T) {
			c, lands := start()
			c.Gold -= 30000
			lands[0].Buildings = append(lands[0].Buildings, "farm")
			e := Effects{Ruler: true}
			switch name {
			case "team":
				e.Economist = true
				e.ActiveOthers = 3
			case "tax":
				c.TaxRate = 5000
			case "expansion":
				for range 9 {
					lands = append(lands, Land{Population: 12, Soldiers: 1, Buildings: []string{"farm", "factory"}})
				}
			}
			for day := int64(1); day <= 240; day++ {
				before := c
				Advance(day, &c, lands, e)
				if c.Gold < 0 || c.Food < 0 || c.Industry < 0 || c.Report.GoldDelta != c.Gold-before.Gold || c.Report.IndustryDelta != c.Industry-before.Industry || c.Report.FoodDelta != c.Food-before.Food || c.Quarantine != max(0, 4-int(day)) {
					t.Fatal(day, "ledger")
				}
				if c.Report.Starving || c.Report.Shortage || c.Happiness > 10000 || c.Happiness < 0 {
					t.Fatal(day, "supply")
				}
				for _, p := range lands {
					if p.Population > 25 || p.Population < 0 || p.Growth > 99 {
						t.Fatal(day, p)
					}
				}
				if day == 8 || day == 56 || day == 240 {
					t.Logf("day=%d gold=%d food=%d industry=%d happiness=%d", day, c.Gold, c.Food, c.Industry, c.Happiness)
				}
			}
			if name == "tax" && c.Happiness != 0 || name != "tax" && lands[0].Population != 25 {
				t.Fatal("growth")
			}
		})
	}
}

func TestDecline(t *testing.T) {
	c := Country{Happiness: 10000}
	lands := []Land{{Population: 25}}
	for day, want := range []int64{25, 25, 25, 22, 19, 17, 13, 10, 8, 6, 4, 3, 2, 1, 0} {
		Advance(int64(day+1), &c, lands, Effects{Abandoned: true})
		if lands[0].Population != want || c.IdleDays != day+1 || c.HungerDays != day+1 {
			t.Fatal(day+1, lands, c)
		}
	}
	lands[0].Population = 10
	c.Food = 300
	Advance(16, &c, lands, Effects{})
	if c.Report.Starving || c.Food != 0 || c.HungerDays != 0 || c.IdleDays != 0 {
		t.Fatal("exact ration", c)
	}
}
