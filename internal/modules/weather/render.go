package weather

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"pitwall/internal/display"
	"pitwall/internal/modules/common"
	"strings"
	"time"
)

func num(v float64) string { return fmt.Sprintf("%.0f", math.RoundToEven(v)) }
func (w *Weather) unit() string {
	if w.cfg.Units == "metric" {
		return "°C"
	}
	return "°F"
}
func (w *Weather) windUnit() string {
	if w.cfg.Units == "metric" {
		return "KMH"
	}
	return "MPH"
}
func compass(d int) string {
	return []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}[int(math.RoundToEven(float64((d%360+360)%360)/45))%8]
}
func warningColors(a Alert) (color.RGBA, color.RGBA) {
	if strings.Contains(a.Event, "Tornado") {
		return common.RGB(180, 0, 0), common.RGB(80, 0, 0)
	}
	if strings.Contains(a.Event, "Flood") {
		return common.RGB(0, 60, 180), common.RGB(0, 20, 80)
	}
	return common.RGB(180, 90, 0), common.RGB(80, 35, 0)
}
func icon(img draw.Image, x, y int) {
	rows := []uint16{0b0000111110000, 0b0001000001000, 0b0010001000100, 0b0100001000010, 0b1000001000001, 0b1000001000001, 0b1000001000001, 0b1000001000001, 0b1000000000001, 0b0100000000010, 0b0010001000100, 0b0001000001000, 0b0000111110000}
	for yy, row := range rows {
		for xx := 0; xx < 13; xx++ {
			if row&(1<<(12-xx)) != 0 {
				img.Set(x+xx, y+yy, common.White)
			}
		}
	}
}
func warningText(img draw.Image, a Alert, compact bool) {
	iconY, textY, untilY := 30, 72, 108
	if compact {
		iconY, textY, untilY = 101, 119, 147
	}
	icon(img, 57, iconY)
	words := strings.Fields(strings.ToUpper(a.Event))
	mid := len(words) / 2
	common.Text(img, 64, textY, 1, common.Trim(strings.Join(words[:mid], " "), 21), common.White)
	common.Text(img, 64, textY+12, 1, common.Trim(strings.Join(words[mid:], " "), 21), common.White)
	common.Small(img, 64, untilY, "UNTIL", common.RGB(255, 220, 0))
	exp := common.Trim(a.Expires, 20)
	if t, err := time.Parse(time.RFC3339, a.Expires); err == nil {
		exp = t.Local().Format("3:04 PM")
	}
	common.Text(img, 64, untilY+10, 1, exp, common.RGB(255, 200, 0))
	if a.PDS && !compact {
		common.Small(img, 64, 20, "PDS", common.RGB(255, 255, 0))
	}
}
func (w *Weather) Render(img draw.Image, now time.Time) {
	w.renderMu.Lock()
	defer w.renderMu.Unlock()
	d, alerts, err, alertErr, checked := w.snapshot()
	alerts = activeAlerts(alerts, now)
	var warning *Alert
	for _, a := range alerts {
		if takeover(a) {
			copy := a
			warning = &copy
			break
		}
	}
	if warning != nil {
		key := warning.Event + warning.Expires + warning.DamageThreat + fmt.Sprint(warning.PDS)
		if key != w.takeoverKey {
			w.takeoverKey = key
			w.takeoverSince = now
		}
		elapsed := now.Sub(w.takeoverSince)
		if elapsed < 60*time.Second {
			bright, dim := warningColors(*warning)
			bg := dim
			if now.UnixMilli()/500%2 == 0 {
				bg = bright
			}
			if elapsed < 600*time.Millisecond {
				bg = common.RGB(0, 0, 0)
				if elapsed.Milliseconds()/100%2 == 0 {
					bg = common.White
				}
				display.FillRect(img, img.Bounds(), bg)
				return
			}
			display.FillRect(img, img.Bounds(), bg)
			warningText(img, *warning, false)
			return
		}
	} else {
		w.takeoverKey = ""
	}
	display.FillRect(img, image.Rect(0, 0, 128, 17), common.RGB(8, 13, 20))
	display.DrawSmallText(img, 7, 6, "WEATHER", common.RGB(82, 181, 244))
	display.DrawSmallText(img, 74, 6, now.Local().Format("Mon 2 Jan"), common.Dim)
	if d == nil {
		msg := "LOADING..."
		if w.cfg.Lat == nil || w.cfg.Lon == nil {
			msg = "NO LOCATION"
		}
		if err != "" {
			msg = "FETCH ERROR"
		}
		common.Small(img, 64, 50, msg, common.Dim)
	} else {
		display.DrawSmallText(img, 7, 25, "CURRENT CONDITIONS", common.Dim)
		scale := 4
		if len(num(d.Temp)) > 2 {
			scale = 3
		}
		display.DrawText(img, 7, 37, scale, num(d.Temp), common.White)
		display.DrawText(img, 11+display.TextWidth(num(d.Temp), scale), 40, 1, strings.TrimPrefix(w.unit(), "°"), common.Dim)
		words := strings.Fields(d.Condition)
		for i := 0; i < len(words) && i < 2; i++ {
			display.DrawSmallText(img, 78, 41+i*9, common.Trim(words[i], 12), common.Dim)
		}
		display.DrawSmallText(img, 7, 73, "FEELS "+num(d.Feels), common.Dim)
		display.DrawSmallText(img, 70, 73, "H "+num(d.High)+" L "+num(d.Low), common.Dim)
		display.FillRect(img, image.Rect(7, 84, 121, 85), common.RGB(39, 47, 58))
		display.DrawSmallText(img, 7, 92, "WIND", common.Dim)
		display.DrawSmallText(img, 70, 92, "HUMIDITY", common.Dim)
		display.DrawText(img, 7, 102, 1, num(d.Wind)+" "+w.windUnit(), common.White)
		display.DrawText(img, 70, 102, 1, fmt.Sprintf("%d%%", d.Humidity), common.White)
	}
	if warning != nil {
		_, dim := warningColors(*warning)
		display.FillRect(img, image.Rect(0, 97, 128, 180), dim)
		warningText(img, *warning, true)
	} else {
		display.FillRect(img, image.Rect(7, 115, 121, 116), common.RGB(39, 47, 58))
		display.DrawSmallText(img, 7, 122, "3 DAY FORECAST", common.RGB(82, 181, 244))
		if d == nil || len(d.Days) == 0 {
			common.Small(img, 64, 145, "NO FORECAST", common.Dim)
		} else {
			for i, day := range d.Days {
				if i >= 3 {
					break
				}
				y := 135 + i*16
				display.DrawSmallText(img, 7, y, day.Start.Format("Mon"), common.Dim)
				display.DrawSmallText(img, 31, y, common.Trim(day.Condition, 11), common.Dim)
				display.DrawText(img, 84, y-1, 1, num(day.High), common.White)
				display.DrawSmallText(img, 108, y, num(day.Low), common.Dim)
			}
		}
	}
	common.Line(img, 179, common.RGB(40, 40, 50))
	if len(alerts) > 0 {
		display.FillRect(img, image.Rect(0, 180, 128, 192), common.RGB(30, 25, 0))
		names := []string{}
		for _, a := range alerts {
			names = append(names, a.Event)
		}
		text := strings.ToUpper(strings.Join(names, "  *  "))
		width := display.SmallTextWidth(text)
		x := 128 - int(now.UnixMilli()/100)%max(1, width+128)
		display.DrawSmallText(img, x, 183, text, common.RGB(255, 220, 0))
	} else {
		message := "ALL CLEAR"
		fg := common.RGB(0, 140, 0)
		if !checked || alertErr != "" {
			message = "ALERTS UNAVAILABLE"
			fg = common.Dim
		}
		display.FillRect(img, image.Rect(0, 180, 128, 192), common.RGB(0, 22, 0))
		common.Small(img, 64, 183, message, fg)
	}
}
func (w *Weather) RenderWidget(img draw.Image, now time.Time) {
	d, _, err, _, _ := w.snapshot()
	h := img.Bounds().Dy()
	if d == nil {
		msg := "LOADING..."
		if w.cfg.Lat == nil || w.cfg.Lon == nil {
			msg = "NO LOCATION"
		}
		if err != "" {
			msg = err
		}
		common.Small(img, 64, h/2-2, common.Trim(msg, 32), common.Dim)
		return
	}
	display.DrawSmallText(img, 7, 5, "WEATHER", common.RGB(82, 181, 244))
	display.DrawSmallText(img, 90, 5, "NOW", common.Dim)
	temp := num(d.Temp)
	scale := 3
	if len(temp) > 2 {
		scale = 2
	}
	display.DrawText(img, 7, 18, scale, temp, common.White)
	display.DrawText(img, 10+display.TextWidth(temp, scale), 19, 1, strings.TrimPrefix(w.unit(), "°"), common.Dim)
	words := strings.Fields(d.Condition)
	for i := 0; i < len(words) && i < 2; i++ {
		display.DrawSmallText(img, 65, 20+i*9, common.Trim(words[i], 12), common.Dim)
	}
	display.DrawSmallText(img, 7, 49, "H "+num(d.High)+" L "+num(d.Low), common.Dim)
	display.DrawSmallText(img, 76, 49, compass(d.Degrees)+" "+num(d.Wind), common.Dim)
	if h >= 90 {
		display.DrawSmallText(img, 7, 68, fmt.Sprintf("HUMIDITY %d%%", d.Humidity), common.Dim)
	}
}
