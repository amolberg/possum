// possum makes a running PC look like it is off.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/amolberg/possum/internal/app"
	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/session"
)

// version is set by the build.
var version = "dev"

const usage = `possum makes a running PC look like it is off.

Usage:
  possum sleep [--confirm] [--for DURATION]
                          turn off all lights and monitors, and lock the session
  possum wake             put everything back
  possum status           show whether the PC is playing dead
  possum devices          list the lights and monitors possum can control
  possum lights on|off    switch motherboard and graphics card lighting for good
  possum version

While the PC plays dead, type your password as you would on the lock screen to
wake it up, or run "possum wake", for example over SSH.

Options for sleep:
  --confirm         ask first, in a dialog window
  --for DURATION    wake up again after e.g. 30s or 8h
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
		return devices(ctx, possum)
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
		if ok, err := confirm(ctx, possum.Config.Lock); err != nil || !ok {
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

func devices(ctx context.Context, possum *app.App) error {
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tSTATUS")
	for _, d := range possum.Devices() {
		status := "ok"
		if err := d.Access(); err != nil {
			status = err.Error()
		}
		fmt.Fprintf(table, "%s\t%s\t%s\n", d.ID(), d.Name(), status)
	}
	monitors, err := display.Detect(ctx, possum.Config.Monitors)
	for _, m := range monitors {
		fmt.Fprintf(table, "-\tMonitor %s\tok (%s)\n", m.Name, m.Method)
	}
	return errors.Join(table.Flush(), err)
}
