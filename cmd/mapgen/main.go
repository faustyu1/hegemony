package main

import (
	"encoding/json"
	"flag"
	"hegemony/internal/render"
	"hegemony/internal/world"
	"log"
	"os"
)

func main() {
	seed := flag.Uint64("seed", 42, "seed of the first archipelago")
	image := flag.String("png", "", "optional public image path")
	flag.Parse()
	m := world.Expand(world.Generate(*seed))
	if *image != "" {
		data, err := render.PNG(m, nil)
		if err != nil {
			log.Fatal(err)
		}
		if err = os.WriteFile(*image, data, 0644); err != nil {
			log.Fatal(err)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(m); err != nil {
		log.Fatal(err)
	}
}
