package main

//go:generate node ../../frontend/shell/icon.mjs
//go:generate go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico ../../frontend/src/pissel.ico -o icon_windows_amd64.syso

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/yashrajsd/pissel/frontend"
	"github.com/yashrajsd/pissel/internal/app"
	"github.com/yashrajsd/pissel/internal/mcp"
	"github.com/yashrajsd/pissel/internal/ui"
)

func main() {
	var (
		configPath  = flag.String("config", "", "Path to config.json (defaults to user config dir)")
		showVer     = flag.Bool("version", false, "Print version and exit")
		inputPath   = flag.String("input", "", "Process an image file headlessly instead of launching desktop app")
		outPath     = flag.String("out", "", "Optional output file path when using -input")
		formatFlag  = flag.String("format", "", "Override export format: markdown or json")
		devFlag     = flag.Bool("dev", false, "Enable developer mode for this run")
		hotkeyFlag  = flag.String("hotkey", "", "Override global shortcut (e.g. Ctrl+Shift+X)")
		showResult  = flag.Bool("result-window", false, "Open quick preview window automatically after capture")
		copyFlag    = flag.Bool("copy", false, "Copy result to clipboard when using -input")
		minimized   = flag.Bool("tray", false, "Start minimized in the Windows system tray without opening the main window")
		mcpStdio    = flag.Bool("mcp-stdio", false, "Run stdio-to-localhost MCP bridge adapter for stdio-only clients")
		mcpEndpoint = flag.String("mcp-endpoint", "", "Target localhost MCP endpoint for -mcp-stdio")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("Pissel v%s\n", app.Version)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Stdio MCP bridge adapter for stdio-only clients (connects to the running app's localhost server).
	if *mcpStdio {
		endpoint := *mcpEndpoint
		if endpoint == "" {
			endpoint = fmt.Sprintf("http://127.0.0.1:%d/mcp", mcp.DefaultPort)
		}
		if err := mcp.RunStdioBridge(ctx, endpoint, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "mcp stdio bridge error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if *inputPath == "" {
		release, err := app.AcquireDesktop(*minimized)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Cannot initialize Pissel: %v\n", err)
			os.Exit(1)
		}
		if release == nil {
			return
		}
		defer release()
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
	if *inputPath == "" && !*mcpStdio {
		svc.Memory.StartIndex(ctx)
	}
	defer func() {
		if err := svc.Close(); err != nil {
			logger.Warn("OCR engine shutdown error", "err", err)
		}
	}()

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

	// Start the embedded desktop UI server (localhost-only, token-protected).
	uiSrv := ui.NewServer(svc, frontend.FS(), logger)
	tray := app.NewTrayApp(svc)
	svc.WarmSpeech()
	uiSrv.EnableUpdates(ctx, stop)
	uiSrv.SetDebugHandler(tray.RequestDebug)
	uiSrv.SetExplainHandler(tray.RequestExplain)
	uiSrv.SetTranslateHandler(tray.RequestTranslate)
	uiSrv.SetStudyHandler(tray.RequestStudy)
	uiSrv.SetGuideHandler(tray.RequestGuide)
	_, err = uiSrv.Start(ctx)
	if err != nil {
		logger.Error("failed to start desktop UI server", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := uiSrv.Stop(context.Background()); err != nil {
			logger.Warn("UI server shutdown error", "err", err)
		}
	}()

	// Desktop only: hide the Python import and model load behind UI startup.
	warmCtx, cancelWarm := context.WithCancel(ctx)
	warmDone := make(chan struct{})
	go func() {
		defer close(warmDone)
		if err := svc.OCRManager().WarmPaddle(warmCtx); err != nil && warmCtx.Err() == nil {
			logger.Warn("OCR preload failed; will retry on capture", "err", err)
		} else if warmCtx.Err() == nil && svc.OCRManager().ActiveID() == "paddle_ocr" {
			svc.Broadcast(app.ServiceEvent{Type: "ocr_engines_updated", Payload: map[string]any{"engines": svc.OCRManager().ListEngines()}})
		}
	}()
	defer func() { cancelWarm(); <-warmDone }()

	// Auto-start MCP server only if the user previously enabled AI Integration.
	if cfg.MCP.Enabled || cfg.MCP.AutoStart {
		if err := svc.MCP().Start(ctx); err != nil {
			logger.Warn("failed to auto-start MCP server", "err", err)
			svc.RecordActivity("error", "MCP auto-start failed: "+err.Error())
		}
	}
	defer func() {
		if err := svc.MCP().Stop(context.Background()); err != nil {
			logger.Warn("MCP server shutdown error", "err", err)
		}
	}()

	logger.Info("starting Pissel desktop",
		"version", app.Version,
		"hotkey", cfg.Hotkey,
		"default_format", cfg.DefaultFormat,
		"developer_mode", cfg.DeveloperMode,
		"mcp_enabled", cfg.MCP.Enabled,
	)

	openMainUI := func(route string) {
		if err := uiSrv.ShowDesktop(route); err != nil {
			logger.Warn("failed to open desktop window", "err", err)
		}
	}

	if !*minimized {
		go openMainUI("")
	}

	tray.SetOpenUIFunc(openMainUI)
	if err := tray.Run(ctx); err != nil {
		logger.Error("tray exited with error", "err", err)
		os.Exit(1)
	}
	logger.Info("shutting down gracefully")
}
