package app

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"sonara/internal/convtools"
)

func consultationArgs(kind, id string) ([]string, error) {
	args := []string{"chat"}
	switch kind {
	case convtools.All:
		return args, nil
	case convtools.Topic, convtools.Conversation:
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("falta el ID de %s", kind)
		}
		return append(args, "--"+kind, id), nil
	default:
		return nil, fmt.Errorf("contexto desconocido: %q", kind)
	}
}

func (a *App) OpenConsultation(kind, id string) error {
	args, err := consultationArgs(kind, id)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// The consultation closes itself once this window's process is gone.
	args = append(args, "--parent", strconv.Itoa(os.Getpid()))
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
