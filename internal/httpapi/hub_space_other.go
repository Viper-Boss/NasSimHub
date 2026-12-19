//go:build !linux

package httpapi

func hubHostMetrics(string) (*float64, *float64, *float64) { return nil, nil, nil }

func hubSpace(dir string, need int64) bool { return false }
