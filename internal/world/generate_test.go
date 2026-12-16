package world

import (
	"reflect"
	"testing"
)

func TestGenerateWithConfigModes(t *testing.T) {
	modes := []string{"landlocked", "continent", "archipelago", "islands"}
	for _, mode := range modes {
		cfg := Config{Seed: 12345, Provinces: 80, WaterMode: mode, Islandness: 60, Rivers: 40, Hills: 35}
		m1, s1 := GenerateWithConfig(cfg)
		m2, s2 := GenerateWithConfig(cfg)
		if !reflect.DeepEqual(m1, m2) || s1 != s2 {
			t.Fatalf("%s: non-deterministic generation", mode)
		}
		if len(m1.Provinces) != 80 || s1.Provinces != 80 {
			t.Fatalf("%s: got %d provinces", mode, len(m1.Provinces))
		}
		if mode == "landlocked" {
			if s1.Coast != 0 {
				t.Fatalf("landlocked has %d coastal provinces", s1.Coast)
			}
			if s1.Islands != 1 {
				t.Fatalf("landlocked has %d islands, want 1", s1.Islands)
			}
		} else {
			if s1.Coast == 0 {
				t.Fatalf("%s has no coast", mode)
			}
		}
		seen := map[[2]int]bool{}
		for _, b := range m1.Borders {
			if b.A < 1 || b.B > 80 || b.A >= b.B {
				t.Fatalf("%s: invalid border %+v", mode, b)
			}
			k := [2]int{b.A, b.B}
			if seen[k] {
				t.Fatalf("%s: duplicate border %+v", mode, b)
			}
			seen[k] = true
		}
	}
}

func TestGenerateWithConfigSizes(t *testing.T) {
	for _, n := range []int{24, 50, 180, 350} {
		m, s := GenerateWithConfig(Config{Seed: uint64(n), Provinces: n, WaterMode: "archipelago", Islandness: 50, Rivers: 30, Hills: 40})
		if len(m.Provinces) != n || s.Provinces != n {
			t.Fatalf("n=%d: got %d", n, len(m.Provinces))
		}
		for i, p := range m.Provinces {
			if p.ID != i+1 || len(p.Polygon) < 3 {
				t.Fatalf("n=%d: bad province %d", n, p.ID)
			}
		}
	}
}
