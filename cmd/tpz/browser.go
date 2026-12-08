package main

import (
	"os/exec"
	"runtime"
)

// openBrowser asks the operating system to open a URL in the default
// browser. It returns once the request is handed over; a machine with no
// browser or no desktop reports an error, and the address printed at
// start-up still stands.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // no zombie; the outcome does not matter to the server
	return nil
}
