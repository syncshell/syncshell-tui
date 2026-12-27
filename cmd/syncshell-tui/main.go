// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Command syncshell-tui is a terminal control surface for a Syncthing daemon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/launch"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
	"github.com/syncshell/syncshell-tui/internal/tui"
)

var version = "dev"

// shownVersion knows the version of "go install ...@v1.2.3", too, which sets
// nothing at build time.
func shownVersion() string {
	info, ok := debug.ReadBuildInfo()
	if version == "dev" && ok && strings.HasPrefix(info.Main.Version, "v") && !strings.Contains(info.Main.Version, "-") {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return version
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "syncshell-tui:", err)
		os.Exit(1)
	}
}

// options holds the parsed command line.
type options struct {
	discovery   syncthing.DiscoveryOptions
	icons       string
	color       string
	theme       string
	intro       bool
	showVersion bool
}

func parseOptions(args []string, errorOutput io.Writer) (options, error) {
	flags := flag.NewFlagSet("syncshell-tui", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	var parsed options
	discovery := &parsed.discovery
	flags.StringVar(&discovery.ConfigPath, "config", "", "path to Syncthing config.xml")
	flags.StringVar(&discovery.Endpoint, "endpoint", "", "Syncthing GUI URL or Unix socket")
	flags.StringVar(&discovery.CredentialFile, "api-key-file", "", "private file containing the API key")
	flags.StringVar(&discovery.TLSCertificate, "tls-certificate", "", "pinned TLS certificate")
	flags.StringVar(&discovery.ExpectedDeviceID, "expected-device-id", "", "required daemon device ID")
	flags.BoolVar(&discovery.InsecureTLS, "insecure-tls", false, "disable TLS verification for this target")
	flags.StringVar(&parsed.icons, "icons", "auto", "icon profile: auto, nerd, unicode, or ascii")
	flags.StringVar(&parsed.color, "color", "auto", "color mode: auto, always, or never")
	flags.StringVar(&parsed.theme, "theme", tui.ThemeAuto, "TUI theme: auto, dark, light, or a discovered theme name")
	flags.BoolVar(&parsed.intro, "intro", true, "let the logo move, after the start and while something is transferred")
	flags.BoolVar(&parsed.showVersion, "version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() != 0 {
		return options{}, errors.New("unexpected positional arguments")
	}
	return parsed, nil
}

func run(ctx context.Context, args []string, input io.Reader, output, errorOutput io.Writer) error {
	parsed, err := parseOptions(args, errorOutput)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if parsed.showVersion {
		fmt.Fprintln(output, shownVersion())
		return nil
	}
	var iconProfile tui.IconProfile
	var findFont func(context.Context) bool
	if parsed.icons == "auto" {
		var fonts bool
		if iconProfile, fonts = tui.DetectIcons(os.Getenv); fonts {
			findFont = tui.NerdFontInstalled
		}
	} else if iconProfile, err = tui.ParseIconProfile(parsed.icons); err != nil {
		return err
	}
	themes, err := tui.NewThemeCatalog(parsed.theme)
	if err != nil {
		return err
	}
	colorPolicy, err := resolveColorPolicy(parsed.color, os.Environ())
	if err != nil {
		return err
	}
	modelOptions := tui.Options{
		Icons: iconProfile, IconsAuto: parsed.icons == "auto", FindFont: findFont, Themes: themes,
		PreferredColorProfile: colorPolicy.profile,
		ColorLocked:           colorPolicy.locked,
		Intro:                 parsed.intro,
		Memory:                tui.MemoryPath(),
	}
	var model tui.Model
	target, err := syncthing.Discover(ctx, parsed.discovery)
	switch {
	case errors.Is(err, syncthing.ErrConfigNotFound):
		// Syncthing never ran: offer to start it, then connect as usual.
		var found *syncthing.Client
		defer func() {
			if found != nil {
				found.Close()
			}
		}()
		model = tui.NewFirstStart(ctx, tui.FirstStart{
			Installed: launch.Installed(),
			Start:     launch.Start,
			Connect: func(ctx context.Context) (tui.Client, error) {
				target, err := syncthing.Discover(ctx, parsed.discovery)
				if err != nil {
					return nil, err
				}
				if found, err = syncthing.NewClient(target); err != nil {
					return nil, err
				}
				return found, nil
			},
		}, modelOptions)
	case err != nil:
		return err
	default:
		client, err := syncthing.NewClient(target)
		if err != nil {
			return err
		}
		defer client.Close()
		model = tui.New(ctx, client, modelOptions)
	}

	programOptions := []tea.ProgramOption{
		tea.WithInput(input),
		tea.WithOutput(output),
		// The first screen waits for a frame of this clock.
		tea.WithFPS(120),
	}
	if colorPolicy.force {
		programOptions = append(programOptions,
			tea.WithColorProfile(colorPolicy.profile))
	}
	program := tea.NewProgram(model, programOptions...)
	surviveThemeSignal()
	final, err := program.Run()
	fmt.Fprint(output, tui.StopColorReports)
	if err != nil {
		return fmt.Errorf("run terminal interface: %w", err)
	}
	model, ok := final.(tui.Model)
	if !ok {
		return errors.New("terminal interface returned invalid state")
	}
	return model.Err()
}
