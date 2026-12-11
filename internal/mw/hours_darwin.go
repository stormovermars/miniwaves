//go:build darwin

package mw

func osLocale() string { return runOut("defaults", "read", "-g", "AppleLocale") }
