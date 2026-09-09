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
	target, err := syncthing.Discover(ctx, options)
	if err != nil {
		return err
	}
	client, err := syncthing.NewClient(target)
	if err != nil {
		return err
	}
	defer client.Close()

	program := tea.NewProgram(tui.New(ctx, client), tea.WithInput(input), tea.WithOutput(output))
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
