package world

import (
	"reflect"
	"testing"
)

func TestMap(t *testing.T) {
	m := Generate(42)
	if !reflect.DeepEqual(m, Generate(42)) || len(m.Provinces) != 100 {
		t.Fatal("unstable map")
	}
	special := 0
	for _, p := range m.Provinces {
		if p.Modifier != "none" {
			special++
		}
		if len(p.Polygon) < 3 {
			t.Fatal(p.ID)
		}
	}
	if special != 30 {
		t.Fatal(special)
	}
	seen := map[[2]int]bool{}
	for _, b := range m.Borders {
		key := [2]int{b.A, b.B}
		if b.A >= b.B || seen[key] {
			t.Fatal(b)
		}
		seen[key] = true
	}
	if len(seen) < 150 {
		t.Fatal(len(seen))
	}
}

func TestExpansion(t *testing.T) {
	old := Generate(42)
	m := Expand(old)
	if len(m.Provinces) != 560 || !reflect.DeepEqual(old.Provinces, m.Provinces[:100]) || !reflect.DeepEqual(old.Borders, m.Borders[:len(old.Borders)]) || !reflect.DeepEqual(m, Expand(m)) {
		t.Fatal("expansion changed existing geography")
	}
	seen := map[[2]int]bool{}
	for _, b := range m.Borders {
		k := [2]int{b.A, b.B}
		if b.A >= b.B || seen[k] || b.B > 560 {
			t.Fatal(b)
		}
		seen[k] = true
	}
	special := 0
	for i, p := range m.Provinces {
		if p.ID != i+1 || len(p.Polygon) < 3 {
			t.Fatal(p.ID)
		}
		if p.Modifier != "none" {
			special++
		}
		if i >= 100 {
			for _, v := range p.Polygon {
				if v.X >= 0 && v.X <= 1600 && v.Y >= 0 && v.Y <= 1200 {
					t.Fatal("overlap", p.ID)
				}
			}
		}
	}
	if special != 168 {
		t.Fatal(special)
	}
}
