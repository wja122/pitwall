package catalog

import (
	"pitwall/internal/modules"
	"pitwall/internal/modules/f1countdown"
	"pitwall/internal/modules/f1timing"
	"pitwall/internal/modules/home"
	"pitwall/internal/modules/sports"
	"pitwall/internal/modules/weather"
)

func New() *modules.Registry {
	return modules.NewRegistry(f1countdown.Spec(), f1timing.Spec(), home.Spec(), weather.Spec(), sports.ScoreboardSpec(), sports.SlateSpec())
}
