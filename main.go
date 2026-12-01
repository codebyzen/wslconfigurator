// wslconfigurator is a terminal UI for inspecting and managing WSL
// distributions: list, sizes, export/import, move, delete and clean
// installs from minimal root filesystems.
package main

import (
	"fmt"
	"os"
	"os/exec"

	"wslconfigurator/internal/tui"
)

func main() {
	if _, err := exec.LookPath("wsl.exe"); err != nil {
		fmt.Fprintln(os.Stderr, "wsl.exe not found. Install WSL first: wsl --install --no-distribution")
		os.Exit(1)
	}
	if err := tui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
