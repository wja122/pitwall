package web

import "pitwall/internal/systemstats"

func systemStats() map[string]any { return systemstats.Snapshot() }
