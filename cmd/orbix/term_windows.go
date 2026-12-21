//go:build windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

func readPasswordPrompt(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	handle := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err == nil {
		// Disable echo on interactive Windows console.
		if err := windows.SetConsoleMode(handle, mode&^windows.ENABLE_ECHO_INPUT); err == nil {
			defer func() {
				_ = windows.SetConsoleMode(handle, mode)
				fmt.Fprintln(os.Stderr)
			}()
		}
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
