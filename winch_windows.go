//go:build windows

package main

import "os"

// notifyResize é um no-op no Windows: não existe SIGWINCH e a TUI depende de
// stty, então lá só o modo linha funciona.
func notifyResize(ch chan os.Signal) func() { return func() {} }
