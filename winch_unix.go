//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyResize avisa quando a janela muda de tamanho (SIGWINCH) e devolve a
// função que cancela o aviso.
func notifyResize(ch chan os.Signal) func() {
	signal.Notify(ch, syscall.SIGWINCH)
	return func() { signal.Stop(ch) }
}
