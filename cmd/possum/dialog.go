package main

import (
	"context"
	"errors"
	"os/exec"
)

// confirm asks whether to play dead, with whichever dialog program the desktop
// has.
func confirm(ctx context.Context, locks bool) (bool, error) {
	text := "Your PC keeps running, but all lights and monitors turn off.\n\n"
	if locks {
		text += "To wake it up, type your password and press Enter."
	} else {
		text += "To wake it up, run \"possum wake\", for example over SSH."
	}
	const title, yes = "Play dead?", "Play dead"
	var cmd *exec.Cmd
	if _, err := exec.LookPath("kdialog"); err == nil {
		cmd = exec.CommandContext(ctx, "kdialog", "--title", title, "--icon", "possum",
			"--yes-label", yes, "--no-label", "Cancel", "--yesno", text)
	} else if _, err := exec.LookPath("zenity"); err == nil {
		cmd = exec.CommandContext(ctx, "zenity", "--question", "--title", title,
			"--ok-label", yes, "--cancel-label", "Cancel", "--text", text)
	} else {
		return false, errors.New("--confirm needs kdialog or zenity")
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return err == nil, err
}

func showError(ctx context.Context, err error) {
	if exec.CommandContext(ctx, "kdialog", "--title", "possum", "--error", err.Error()).Run() != nil {
		exec.CommandContext(ctx, "zenity", "--error", "--title", "possum", "--no-markup", "--text", err.Error()).Run()
	}
}
