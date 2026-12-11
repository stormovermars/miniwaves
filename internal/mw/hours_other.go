//go:build !darwin && !windows

package mw

func osLocale() string { return "" }
