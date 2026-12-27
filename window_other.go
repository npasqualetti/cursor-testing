//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
)

// showWindow serves the interface for a browser on non-Windows systems.
func showWindow(url, _ string) error {
	fmt.Println("Riftbound Bulk Sorter running at", url)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	return nil
}

func fatal(err error) { fmt.Fprintln(os.Stderr, err) }

// copyToClipboard leaves copying to the browser.
func copyToClipboard(string) error { return errors.New("no native clipboard") }
