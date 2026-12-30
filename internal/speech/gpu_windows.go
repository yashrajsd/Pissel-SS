package speech

import (
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

//go:embed directml.py
var directMLScript string

func GPUInstalled() bool {
	if !neuralAvailable() {
		return false
	}
	for _, f := range []string{"python.exe", "onnxruntime/capi/DirectML.dll", "espeakng_loader/espeak-ng.dll"} {
		if _, err := os.Stat(filepath.Join(voiceDir(), "gpu", f)); err != nil {
			return false
		}
	}
	return true
}

type gpuWorker struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	adapter int
	idle    *time.Timer
}

var gpuMu sync.Mutex
var worker *gpuWorker

func closeGPU() {
	if worker == nil {
		return
	}
	if worker.idle != nil {
		worker.idle.Stop()
	}
	worker.input.Close()
	worker.cmd.Process.Kill()
	worker.cmd.Wait()
	worker = nil
}
func ReleaseGPU() { gpuMu.Lock(); defer gpuMu.Unlock(); closeGPU() }

func openGPU(adapter int) error {
	exe := filepath.Join(voiceDir(), "gpu", "python.exe")
	cmd := exec.Command(exe, "-I", "-B", "-u", "-c", directMLScript, strconv.Itoa(adapter))
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return err
	}
	worker = &gpuWorker{cmd: cmd, input: in, output: out, adapter: adapter}
	return nil
}
func gpuAudio(ctx context.Context, adapter, sid int, text string) ([]byte, error) {
	gpuMu.Lock()
	defer gpuMu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if worker != nil && worker.adapter != adapter {
		closeGPU()
	}
	if worker == nil {
		if err := openGPU(adapter); err != nil {
			return nil, err
		}
	}
	w := worker
	if w.idle != nil {
		w.idle.Stop()
		w.idle = nil
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { w.cmd.Process.Kill() })
	var size uint32
	err := json.NewEncoder(w.input).Encode([]any{text, sid})
	if err == nil {
		err = binary.Read(w.output, binary.LittleEndian, &size)
	}
	var wav []byte
	if err == nil && size > 44 && size <= 6<<20 {
		wav = make([]byte, size)
		_, err = io.ReadFull(w.output, wav)
	}
	if !stop() || err != nil || len(wav) == 0 || string(wav[:4]) != "RIFF" {
		closeGPU()
		return nil, errors.New("DirectML voice generation failed")
	}
	var timer *time.Timer
	timer = time.AfterFunc(90*time.Second, func() {
		gpuMu.Lock()
		defer gpuMu.Unlock()
		if worker == w && w.idle == timer {
			closeGPU()
		}
	})
	w.idle = timer
	return wav, nil
}

func WarmGPU(ctx context.Context, adapter int) error {
	if _, err := loadNeural(); err != nil {
		return err
	}
	_, err := gpuAudio(ctx, adapter, 1, "Ready.")
	return err
}
