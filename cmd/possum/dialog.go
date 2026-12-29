package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"

	"github.com/amolberg/possum/internal/config"
)

// windowScript is the settings window. It is set by the build.
var windowScript = "gui/possum-settings.py"

// openWindow replaces this process with the settings window.
func openWindow() error {
	const python = "/usr/bin/python3"
	if err := exec.Command(python, "-c", "import PySide6.QtQuickControls2").Run(); err != nil {
		return errors.New("the settings window needs the packages pyside6 and kirigami-addons; \"possum devices\" and \"possum set\" do the same in the terminal")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return unix.Exec(python, []string{python, windowScript, self}, os.Environ())
}

func confirmSleep(ctx context.Context, cfg config.Config) (bool, error) {
	what := "all lights and monitors turn off"
	if !cfg.Monitors {
		what = "all lights turn off. The monitors stay on"
	}
	how := "To wake it, keep moving the mouse or tapping keys, then unlock it."
	if !cfg.Monitors {
		how = "To wake it, unlock it."
	}
	if !cfg.Lock {
		how = "To wake it, run \"possum wake\", for example over SSH."
	}
	return ask(ctx, "Play dead?", "Play Dead", fmt.Sprintf("Your PC keeps running, but %s.\n\n%s", what, how))
}

func confirmWake(ctx context.Context) (bool, error) {
	return ask(ctx, "Wake up?", "Wake Up", "Your PC is playing dead. Turn everything back on?")
}

// ask shows a question with whichever dialog program the desktop has.
func ask(ctx context.Context, title, yes, text string) (bool, error) {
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
