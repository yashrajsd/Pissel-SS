package ocr

import (
	"context"
	"fmt"
)

// PreparePaddle holds one cancellable reservation across all setup stages.
func (m *Manager) PreparePaddle(ctx context.Context, modelID string) (err error) {
	ins := m.installer
	prof, ok := ins.FindCatalogProfile(EnginePaddleOCR, modelID)
	if !ok || len(prof.Artifacts) == 0 {
		return fmt.Errorf("unknown PaddleOCR model %q", modelID)
	}
	ins.mu.Lock()
	if _, busy := ins.cancels[EnginePaddleOCR]; busy {
		ins.mu.Unlock()
		return fmt.Errorf("PaddleOCR setup is already running")
	}
	ctx, cancel := context.WithCancel(ctx)
	ins.cancels[EnginePaddleOCR] = cancel
	ins.paddleSetup = prof.ID
	ins.modelPct, ins.runtimePct = 0, 0
	ins.mu.Unlock()
	defer func() {
		ins.mu.Lock()
		ins.paddleSetup = ""
		ins.mu.Unlock()
		if err != nil {
			p := InstallProgress{EngineID: EnginePaddleOCR, Target: prof.ID, Phase: "error", State: InstallFailed, Message: "Setup failed", Error: err.Error()}
			if ctx.Err() != nil {
				p.Phase = "cancelled"
				p.State = InstallNotInstalled
				p.Message = "Setup cancelled"
				p.Error = ""
			}
			ins.emit(p)
		}
		cancel()
		ins.mu.Lock()
		delete(ins.cancels, EnginePaddleOCR)
		ins.mu.Unlock()
	}()
	ins.emit(InstallProgress{EngineID: EnginePaddleOCR, Target: prof.ID, Phase: "installing", State: InstallInstalling, Message: "Checking local files", CanCancel: true})
	if err = ctx.Err(); err != nil {
		return err
	}
	base := ins.BaseDir()
	_, _, archives := hasDownloadedPaddleModelArchives(base, prof.ID)
	needModel := !archives && !inspectPaddleModelDirs(base, prof.ID).Valid
	needRuntime := !m.PaddleRuntimeStatus().Valid
	ins.mu.Lock()
	ins.modelPct, ins.runtimePct = 0, 0
	if !needModel {
		ins.modelPct = 100
	}
	if !needRuntime {
		ins.runtimePct = 100
	}
	ins.mu.Unlock()
	// Package installation and model archives use separate directories.
	runtimeResult := make(chan error, 1)
	work, stop := context.WithCancel(ctx)
	defer stop()
	if needRuntime {
		go func() { runtimeResult <- m.prepareRuntime(work, prof.ID) }()
	}
	if needModel {
		_, err = ins.downloadProfile(ctx, EnginePaddleOCR, prof)
		if err != nil {
			stop()
		}
	}
	if needRuntime {
		runtimeErr := <-runtimeResult
		if err == nil {
			err = runtimeErr
		}
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, _, err = m.InstallAndVerifyPaddle(ctx, prof.ID)
	return err
}

func (m *Manager) prepareRuntime(ctx context.Context, modelID string) error {
	ins := m.installer
	ins.emit(InstallProgress{EngineID: EnginePaddleOCR, Target: modelID, Phase: "installing_runtime", State: InstallInstallingRuntime, Message: "Finding compatible Python", CanCancel: true})
	preferred := m.ActiveConfig().PythonPath
	installs := DiscoverPythonInstallations(ctx, preferred)
	py, ok := PickBestPython(installs, preferred)
	if !ok || !py.CompatiblePaddle {
		py, ok = PickBestPython(installs, "")
	}
	if !ok || !py.CompatiblePaddle {
		return fmt.Errorf("model saved. Install 64-bit Python 3.10-3.12 and retry to finish setup")
	}
	return ins.installPaddleDependencies(ctx, py.Path, m.diag)
}
