// possum makes a running PC look like it is off.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/amolberg/possum/internal/app"
	"github.com/amolberg/possum/internal/session"
)

// version is set by the build.
var version = "dev"

const usage = `possum makes a running PC look like it is off.

Usage:
  possum sleep [--confirm] [--for DURATION]
                        turn off lights and monitors, and lock the session
  possum wake           put everything back
  possum status         show whether the PC is playing dead
  possum devices        show all hardware and what happens to it
  possum try DEVICE [DURATION]
                        turn off a single device for 5s, or DURATION
  possum set            show the settings
  possum set NAME VALUE
                        change a setting
  possum lights on|off  switch motherboard and graphics card lighting for good
  possum gui            open the settings window
  possum version

To wake the PC while sitting at it, keep moving the mouse or tapping keys until
the lock screen appears, and unlock it. From elsewhere, run "possum wake", for
example over SSH.

Options for sleep:
  --confirm         ask first, in a dialog window
  --for DURATION    wake up again after e.g. 30s or 8h

Options for devices:
  --json            machine-readable output
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "possum:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string, args []string) error {
	switch command {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "version", "--version":
		fmt.Println("possum", version)
		return nil
	}

	session.JoinDesktop()
	possum, err := app.New()
	if err != nil {
		return err
	}
	switch command {
	case "sleep":
		return sleep(ctx, possum, args)
	case "wake":
		err := possum.Wake(ctx)
		if errors.Is(err, app.ErrAwake) {
			fmt.Println("The PC is already awake.")
			return nil
		}
		return err
	case "status":
		return status(possum)
	case "devices":
		if len(args) > 1 || len(args) == 1 && args[0] != "--json" {
			return errors.New("usage: possum devices [--json]")
		}
		overview, err := possum.Overview(ctx)
		if err != nil {
			return err
		}
		if len(args) == 1 {
			return json.NewEncoder(os.Stdout).Encode(overview)
		}
		printDevices(os.Stdout, overview, wantColor(os.Stdout))
		return nil
	case "try":
		wait := 5 * time.Second
		if len(args) == 2 {
			if wait, err = time.ParseDuration(args[1]); err != nil {
				return err
			}
		} else if len(args) != 1 {
			return errors.New("usage: possum try DEVICE [DURATION]")
		}
		return possum.Try(ctx, args[0], wait, func(message string) { fmt.Println(message) })
	case "set":
		switch len(args) {
		case 0:
			printSettings(os.Stdout, possum)
			return nil
		case 2:
			return possum.Set(args[0], args[1])
		}
		return errors.New("usage: possum set [NAME VALUE]")
	case "gui":
		return openWindow()
	case "lights":
		if len(args) != 1 || args[0] != "on" && args[0] != "off" {
			return errors.New("usage: possum lights on|off")
		}
		return possum.SetLights(ctx, args[0] == "on")
	case "login": // run by possum.service
		return possum.Login(ctx)
	case app.WatchCommand:
		if len(args) != 1 {
			return errors.New("internal command")
		}
		wakeAfter, err := time.ParseDuration(args[0])
		if err != nil {
			return err
		}
		return possum.Watch(ctx, wakeAfter)
	}
	return fmt.Errorf("unknown command %q; see \"possum help\"", command)
}

func sleep(ctx context.Context, possum *app.App, args []string) error {
	flags := flag.NewFlagSet("sleep", flag.ContinueOnError)
	ask := flags.Bool("confirm", false, "ask first, in a dialog window")
	wakeAfter := flags.Duration("for", 0, "wake up again after this time")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 || *wakeAfter < 0 {
		return errors.New("usage: possum sleep [--confirm] [--for DURATION]")
	}
	if *ask {
		st, err := possum.Store.Load()
		if err != nil {
			return err
		}
		if st.Asleep() {
			if ok, err := confirmWake(ctx); err != nil || !ok {
				return err
			}
			return possum.Wake(ctx)
		}
		if ok, err := confirmSleep(ctx, possum.Config); err != nil || !ok {
			return err
		}
	}
	warnings, err := possum.Sleep(ctx, *wakeAfter)
	if err != nil {
		if *ask {
			showError(ctx, err)
		}
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "warning:", warning)
	}
	return nil
}

func status(possum *app.App) error {
	st, err := possum.Store.Load()
	if err != nil {
		return err
	}
	if st == nil {
		fmt.Println("awake")
		return nil
	}
	if st.Asleep() {
		fmt.Println("playing dead since", st.Since.Format("2006-01-02 15:04:05"))
	} else {
		fmt.Println("awake, but not everything was restored; \"possum wake\" tries again")
	}
	for _, warning := range st.Warnings {
		fmt.Println("warning:", warning)
	}
	return nil
}
