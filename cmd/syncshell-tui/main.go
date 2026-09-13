// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
	"github.com/omarchy-QOL/syncshell-tui/internal/tui"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "syncshell-tui:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, input io.Reader, output, errorOutput io.Writer) error {
	flags := flag.NewFlagSet("syncshell-tui", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	var options syncthing.DiscoveryOptions
	flags.StringVar(&options.ConfigPath, "config", "", "path to Syncthing config.xml")
	flags.StringVar(&options.Endpoint, "endpoint", "", "Syncthing GUI URL or Unix socket")
	flags.StringVar(&options.CredentialFile, "api-key-file", "", "private file containing the API key")
	flags.StringVar(&options.TLSCertificate, "tls-certificate", "", "pinned TLS certificate")
	flags.StringVar(&options.ExpectedDeviceID, "expected-device-id", "", "required daemon device ID")
	flags.BoolVar(&options.InsecureTLS, "insecure-tls", false, "disable TLS verification for this target")
	iconProfileName := flags.String("icons", "unicode", "icon profile: unicode, nerd, or ascii")
	colorMode := flags.String("color", "auto", "color mode: auto, always, or never")
	themeName := flags.String("theme", tui.ThemeAuto,
		"TUI theme: auto, terminal, or an Omarchy theme name")
	showVersion := flags.Bool("version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *showVersion {
		fmt.Fprintln(output, version)
		return nil
	}
	iconProfile, err := tui.ParseIconProfile(*iconProfileName)
	if err != nil {
		return err
	}
	themes, err := tui.NewThemeCatalog(*themeName)
	if err != nil {
		return err
	}
	colorPolicy, err := resolveColorPolicy(*colorMode, os.Environ())
	if err != nil {
		return err
	}
	target, err := syncthing.Discover(ctx, options)
	if err != nil {
		return err
	}
	client, err := syncthing.NewClient(target)
	if err != nil {
		return err
	}
	defer client.Close()

	programOptions := []tea.ProgramOption{
		tea.WithInput(input),
		tea.WithOutput(output),
	}
	if colorPolicy.force {
		programOptions = append(programOptions,
			tea.WithColorProfile(colorPolicy.profile))
	}
	program := tea.NewProgram(
		tui.New(ctx, client, tui.Options{
			Icons: iconProfile, Themes: themes,
			PreferredColorProfile: colorPolicy.profile,
			ColorLocked:           colorPolicy.locked,
		}),
		programOptions...,
	)
	themeSignals := make(chan os.Signal, 1)
	signal.Notify(themeSignals, syscall.SIGUSR2)
	defer signal.Stop(themeSignals)
	themeContext, cancelThemeRelay := context.WithCancel(ctx)
	defer cancelThemeRelay()
	go relayThemeSignals(themeContext, program, themeSignals)
	final, err := program.Run()
	if err != nil {
		return fmt.Errorf("run terminal interface: %w", err)
	}
	model, ok := final.(tui.Model)
	if !ok {
		return errors.New("terminal interface returned invalid state")
	}
	return model.Err()
}

func relayThemeSignals(
	ctx context.Context,
	program *tea.Program,
	signals <-chan os.Signal,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-signals:
			program.Send(tui.ThemeReloadMsg{})
		}
	}
}
