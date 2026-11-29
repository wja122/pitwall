# F1 track map artwork

The SVGs in this directory came from the `circuits/white` directory of
https://github.com/MisterSix2295/f1-circuits-svg at commit
`f758ce80bb2f9af014eba35d975436381ce3cba9`. `LICENSE.upstream` contains
the required MIT license notice. `circuits.upstream.json` records the seasons
associated with each layout variant. Filenames such as `monza-6.svg` and
`interlagos-2.svg` retain the upstream layout suffixes.

The display has a 128 × 192 pixel canvas. The map area is 112 × 80 pixels,
centered at x=8–119 and y=48–127. The SVG can have any native size or viewBox;
the asset generator scales it to fit without changing its aspect ratio.
For best results, use a transparent background, a simple light track outline,
and enough space around the shape that the line survives reduction to the LED
display. Sector boundaries and OT markers are optional.

The Go runtime embeds the 77 bitmaps in `png/`, one for the latest listed layout
of each circuit. If F1MV reports a circuit with no matching bitmap, the
pre-start screen falls back to its original countdown and conditions layout.
To regenerate the bitmaps after changing an SVG, run this from the repo root:

```sh
go run ./cmd/pitwall-track-assets
```

Generation needs `rsvg-convert` and ImageMagick's `magick` command on the
development machine. Neither tool is needed by the Go application on the Pi.
The upstream index calls the latest Zandvoort layout `zandvoort`, while its SVG
is `zandvoort-5.svg`; the generator accounts for that mismatch.

The pre-start map appears for Practice 1, 2, and 3 and before Q1. Race and
Sprint pre-start screens show a complete starting grid for at least 30 seconds,
then the map and countdown for 10 seconds, repeating until formation begins. If
the grid is incomplete, the map and countdown remain visible. Qualifying
breaks continue to show the eliminated drivers.

For a local visual check, run `go run ./cmd/pitwall-track-preview` from the
repo root and open http://127.0.0.1:17477. The preview runs the real Go timing
renderer with sample F1MV state; it does not write to the physical display.
Its LED-dot view preserves the 128 × 192 logical pixel count and marks the six
64 × 64 panel boundaries. Dot shape and spacing are illustrative. Enter the
panel's pixel pitch in millimeters to calculate physical dimensions and pixels
per inch. The Race phase selector can show the grid, the map, or the automatic
cycle without waiting for the transition.
