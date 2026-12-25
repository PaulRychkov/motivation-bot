package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

func claimWebViewProfile(owner string) bool {
	name, err := windows.UTF16PtrFromString(`Local\` + owner + `-webview-profile`)
	if err != nil {
		return false
	}
	_, err = windows.CreateMutex(nil, false, name)
	return errors.Is(err, windows.ERROR_ALREADY_EXISTS)
}
