package main

import (
	"log"

	"golang.org/x/sys/windows"
)

// fatal reports why the app cannot start. A windowed program has no console on
// Windows, so without a message box it would just silently not open.
func fatal(err error) {
	text, _ := windows.UTF16PtrFromString("Bastion Terminal не смог запуститься.\n\nТехнически: " + err.Error())
	title, _ := windows.UTF16PtrFromString("Bastion Terminal")
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
	log.Fatal(err)
}
