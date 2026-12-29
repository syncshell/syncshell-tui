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
	readOnly    bool
	showVersion bool
	showDefault bool
	given       map[string]bool // the options that somebody wrote; they win over tui.toml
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
	flags.BoolVar(&parsed.intro, "intro", true, "show the logo after the start")
	flags.BoolVar(&parsed.readOnly, "read-only", false, "look, but change nothing")
	flags.BoolVar(&parsed.showDefault, "default-config", false, "print a tui.toml with every setting and exit")
	flags.BoolVar(&parsed.showVersion, "version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() != 0 {
		return options{}, errors.New("unexpected positional arguments")
	}
	parsed.given = map[string]bool{}
	flags.Visit(func(one *flag.Flag) { parsed.given[one.Name] = true })
	return parsed, nil
}

// settle fills in what tui.toml and the menu say about options nobody wrote.
func (o *options) settle(settings tui.Settings) {
	if !o.given["icons"] {
		o.icons = tui.Choice("icons", settings.Icons)
	}
	if !o.given["theme"] {
		o.theme = tui.Choice("theme", settings.Theme)
	}
	if !o.given["intro"] {
		o.intro = settings.Intro
	}
	if !o.given["read-only"] {
		o.readOnly = settings.ReadOnly
	}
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
	if parsed.showDefault {
		fmt.Fprint(output, tui.DefaultSettings)
		return nil
	}
	settings, problems := tui.ReadSettings(tui.SettingsPath())
	parsed.settle(settings)
	settings.ReadOnly = parsed.readOnly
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
	if err != nil && !parsed.given["theme"] {
		problems = append(problems, err.Error()) // no reason not to start
		themes, err = tui.NewThemeCatalog(tui.ThemeAuto)
	}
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
		Version:               shownVersion(),
		Memory:                tui.MemoryPath(),
		Settings:              settings,
		Problems:              problems,
	}
	var model tui.Model
	discover := func(ctx context.Context) (syncthing.Target, error) {
		target, err := syncthing.Discover(ctx, parsed.discovery)
		target.ReadOnly = parsed.readOnly
		return target, err
	}
	target, err := discover(ctx)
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
				target, err := discover(ctx)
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
