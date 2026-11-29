package clock

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"pitwall/internal/display"
)

func rgb(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }
func small(img draw.Image, y int, text string, c color.RGBA) {
	runes := []rune(strings.ToUpper(text))
	if len(runes) > 32 {
		runes = runes[:32]
	}
	text = string(runes)
	display.DrawSmallText(img, (display.Width-display.SmallTextWidth(text))/2, y, text, c)
}
func line(img draw.Image, y int, c color.RGBA) {
	display.FillRect(img, image.Rect(0, y, display.Width, y+1), c)
}
func rounded(v float64) string { return fmt.Sprintf("%.0f", math.RoundToEven(v)) }

func (c *Clock) render(img draw.Image, now time.Time) {
	display.FillRect(img, image.Rect(0, 0, display.Width, 11), rgb(0, 0, 18))
	small(img, 3, now.Format("Mon Jan 2"), rgb(110, 110, 120))
	line(img, 11, rgb(45, 45, 55))
	timeText := now.Format("3:04")
	width := display.TextWidth(timeText, 3)
	x := (display.Width - width) / 2
	display.DrawText(img, x, 15, 3, timeText, rgb(255, 255, 255))
	display.DrawText(img, x+width+3, 22, 1, now.Format("PM"), rgb(200, 200, 200))
	zone, _ := now.Zone()
	small(img, 41, zone, rgb(255, 140, 0))
	line(img, 52, rgb(45, 45, 45))
	x = (display.Width - display.TextWidth("UTC", 1) - 6 - display.TextWidth("00:00", 1)) / 2
	display.DrawText(img, x, 60, 1, "UTC", rgb(90, 90, 90))
	display.DrawText(img, x+display.TextWidth("UTC", 1)+6, 60, 1, now.UTC().Format("15:04"), rgb(170, 170, 170))
	line(img, 76, rgb(45, 45, 45))
	w, err := c.snapshot()
	if w == nil {
		if err != "" {
			small(img, 84, "WEATHER ERROR", rgb(200, 60, 60))
			small(img, 96, err, rgb(160, 50, 50))
			small(img, 108, "CHECK SETTINGS", rgb(80, 80, 80))
			return
		}
		message := "LOADING..."
		if c.cfg.APIKey == "" {
			message = "NO API KEY"
		}
		small(img, 140, message, rgb(80, 80, 80))
		return
	}
	unit, windUnit := "°F", "MPH"
	if c.cfg.Units == "metric" {
		unit, windUnit = "°C", "M/S"
	}
	small(img, 84, w.City, rgb(180, 180, 180))
	temp := rounded(w.Temp) + unit
	display.DrawText(img, (display.Width-display.TextWidth(temp, 3))/2, 95, 3, temp, rgb(255, 255, 255))
	condition := ""
	for _, word := range strings.Fields(w.Description) {
		candidate := strings.TrimSpace(condition + " " + word)
		if display.SmallTextWidth(candidate) > display.Width {
			break
		}
		condition = candidate
	}
	small(img, 122, condition, rgb(140, 165, 210))
	line(img, 132, rgb(35, 35, 35))
	small(img, 138, "H:"+rounded(w.High)+unit+"  L:"+rounded(w.Low)+unit, rgb(160, 160, 160))
	dirs := []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	degrees := (w.Degrees%360 + 360) % 360
	direction := dirs[int(math.RoundToEven(float64(degrees)/45))%8]
	small(img, 148, fmt.Sprintf("HUM:%d%%  %s%s %s", w.Humidity, rounded(w.Wind), windUnit, direction), rgb(130, 130, 130))
	small(img, 158, "FEELS LIKE "+rounded(w.Feels)+unit, rgb(110, 110, 110))
	small(img, 168, "UPD "+w.Fetched.In(c.zone).Format("3:04 PM"), rgb(60, 60, 60))
}
