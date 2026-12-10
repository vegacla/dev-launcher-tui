//go:build !windows

package tui

func holdNativeTitle(string) (func(), func()) { return nil, func() {} }
