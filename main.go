package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"
	"twist/internal/bbsterm"
	"twist/internal/log"
	_ "twist/internal/proxy" // Import proxy package to register Connect implementation
	"twist/internal/tui"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	tuiMode := flag.Bool("tui", false, "run the experimental full-screen TUI (arg: initial script)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage:\n  twist host[:port]          connect in your terminal (port defaults to %s)\n  twist --tui [script.ts]    experimental full-screen TUI\n\nFlags:\n", bbsterm.DefaultPort)
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Printf("twist %s (%s, %s)\n", version, commit, date)
		return
	}
	if *tuiMode {
		runTUI(flag.Arg(0))
		return
	}

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := bbsterm.Run(flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "twist:", err)
		os.Exit(1)
	}
}

func runTUI(scriptName string) {
	// Set up global panic handler first
	defer func() {
		if r := recover(); r != nil {
			log.Error("GLOBAL PANIC recovered", "error", r, "stack", string(debug.Stack()))
			fmt.Fprintf(os.Stderr, "Application crashed. See twist_debug.log for details.\n")
			os.Exit(1)
		}
	}()

	// Configure debug logging to file for main application
	if err := log.SetFileOutput("twist_debug.log"); err != nil {
		fmt.Printf("Warning: Could not configure debug logging to file: %v\n", err)
	}

	// Add a deadlock detector - log every 30 seconds that we're alive
	go func() {
		for {
			time.Sleep(30 * time.Second)
			log.Debug("HEARTBEAT: Application is alive")
		}
	}()

	// Check if we have a proper TTY
	if !isatty.IsTerminal(os.Stdout.Fd()) {
		fmt.Println("Trade Wars 2002 Client")
		fmt.Println("This application requires a terminal/TTY to run properly.")
		fmt.Println("Please run this in a proper terminal environment.")
		os.Exit(1)
	}

	// Initialize and run the tview application
	app := tui.NewApplication()
	app.SetVersionInfo(version, commit, date)
	app.SetInitialScript(scriptName)

	// On termination signals, shut down through the app so tview restores the
	// terminal (raw mode / alternate screen) and the database is closed.
	// Crashes like SIGSEGV are left to the Go runtime, which prints the real
	// stack trace.
	signalChan := make(chan os.Signal, 1)
	signal.Notify(signalChan, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		sig := <-signalChan
		log.Info("Signal received, shutting down", "signal", sig.String())
		app.Exit()
	}()

	if err := app.Run(); err != nil {
		fmt.Printf("Error running program: %v\n", err)
		os.Exit(1)
	}
}
