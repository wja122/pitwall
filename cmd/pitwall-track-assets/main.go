// pitwall-track-assets rasterizes the latest upstream circuit layout for the
// fixed LED map area. Run it on a development machine after updating SVGs.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const trackDirectory = "internal/modules/f1timing/tracks"

type circuit struct {
	ID      string `json:"id"`
	Layouts []struct {
		ID string `json:"layoutId"`
	} `json:"layouts"`
}

func main() {
	index, err := os.ReadFile(filepath.Join(trackDirectory, "circuits.upstream.json"))
	if err != nil {
		fatal(err)
	}
	var circuits []circuit
	if err := json.Unmarshal(index, &circuits); err != nil {
		fatal(err)
	}
	dest := filepath.Join(trackDirectory, "png")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		fatal(err)
	}
	count := 0
	for _, circuit := range circuits {
		if len(circuit.Layouts) == 0 {
			continue
		}
		layout := circuit.Layouts[len(circuit.Layouts)-1].ID
		input := filepath.Join(trackDirectory, layout+".svg")
		if _, err := os.Stat(input); os.IsNotExist(err) {
			// The upstream index calls the latest Zandvoort layout simply
			// "zandvoort", while the SVG is named "zandvoort-5".
			input = filepath.Join(trackDirectory, fmt.Sprintf("%s-%d.svg", circuit.ID, len(circuit.Layouts)))
		}
		svgPNG, err := exec.Command("rsvg-convert", input).Output()
		if err != nil {
			fatal(fmt.Errorf("rasterize %s: %w", input, err))
		}
		cmd := exec.Command("magick", "png:-", "-trim", "+repage", "-resize", "104x72", "-gravity", "center", "-background", "none", "-extent", "112x80", "-strip", "png:-")
		cmd.Stdin = bytes.NewReader(svgPNG)
		output, err := cmd.Output()
		if err != nil {
			fatal(fmt.Errorf("fit %s: %w", input, err))
		}
		if err := os.WriteFile(filepath.Join(dest, circuit.ID+".png"), output, 0o644); err != nil {
			fatal(err)
		}
		count++
	}
	fmt.Printf("Generated %d track maps in %s\n", count, dest)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
