package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/yashrajsd/pissel/internal/app"
)

func main() {
	var (
		configPath = flag.String("config", "", "Path to config.json (defaults to user config dir)")
		showVer    = flag.Bool("version", false, "Print version and exit")
		inputPath  = flag.String("input", "", "Process an image file headlessly instead of launching tray")
		outPath    = flag.String("out", "", "Optional output file path when using -input")
		formatFlag = flag.String("format", "", "Override export format: markdown or json")
		devFlag    = flag.Bool("dev", false, "Enable developer mode for this run")
		hotkeyFlag = flag.String("hotkey", "", "Override global shortcut (e.g. Ctrl+Shift+X)")
		showResult = flag.Bool("result-window", false, "Open preview window automatically after capture")
		copyFlag   = flag.Bool("copy", false, "Copy result to clipboard when using -input")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("Pixel to Structure v%s\n", app.Version)
		return
	}

	path := *configPath
	if path == "" {
		if p, err := app.DefaultConfigPath(); err == nil {
			path = p
		}
	}

	cfg, err := app.LoadConfig(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to load config: %v (using defaults)\n", err)
		cfg = app.DefaultConfig()
	}

	if *formatFlag != "" {
		cfg.DefaultFormat = app.ExportFormat(strings.ToLower(*formatFlag))
	}
	if *devFlag {
		cfg.DeveloperMode = true
	}
	if *hotkeyFlag != "" {
		cfg.Hotkey = *hotkeyFlag
	}
	if *showResult {
		cfg.ShowResultWindow = true
	}
	cfg.Normalize()

	logger := app.NewLogger(cfg.LogLevel, os.Stderr)
	svc := app.NewService(cfg, path, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Headless single-image mode (useful for CLI pipelines, scripts, and verification).
	if *inputPath != "" {
		rec, err := svc.ProcessImageFile(ctx, *inputPath)
		if err != nil {
			logger.Error("failed to process image", "input", *inputPath, "err", err)
			os.Exit(1)
		}
		output := rec.Markdown
		if cfg.DefaultFormat == app.FormatJSON {
			output = rec.JSON
		}
		if *copyFlag {
			if err := svc.CopyDefaultFormat(rec); err != nil {
				logger.Warn("failed to copy to clipboard", "err", err)
			}
		}
		if *outPath != "" {
			if cfg.DefaultFormat == app.FormatJSON {
				err = svc.SaveJSON(*outPath, rec)
			} else {
				err = svc.SaveMarkdown(*outPath, rec)
			}
			if err != nil {
				logger.Error("failed to write output", "out", *outPath, "err", err)
				os.Exit(1)
			}
			return
		}
		fmt.Print(output)
		return
	}

	logger.Info("starting Pixel to Structure tray",
		"version", app.Version,
		"hotkey", cfg.Hotkey,
		"default_format", cfg.DefaultFormat,
		"developer_mode", cfg.DeveloperMode,
		"ai_enabled", cfg.AI.Enabled,
	)

	tray := app.NewTrayApp(svc)
	if err := tray.Run(ctx); err != nil {
		logger.Error("tray exited with error", "err", err)
		os.Exit(1)
	}
	logger.Info("shutting down gracefully")
}
