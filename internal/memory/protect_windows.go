package memory

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

type blob struct {
	size uint32
	data *byte
}

var crypt = syscall.NewLazyDLL("crypt32.dll")
var protect = crypt.NewProc("CryptProtectData")
var unprotect = crypt.NewProc("CryptUnprotectData")

// DPAPI current-user scope, with system prompts disabled.
func transform(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 128<<20 {
		return nil, errors.New("invalid archive data")
	}
	proc := unprotect
	if encrypt {
		proc = protect
	}
	input := blob{uint32(len(data)), &data[0]}
	var output blob
	ok, _, err := proc.Call(uintptr(unsafe.Pointer(&input)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&output)))
	runtime.KeepAlive(data)
	if ok == 0 {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(output.data))))
	return append([]byte(nil), unsafe.Slice(output.data, output.size)...), nil
}
