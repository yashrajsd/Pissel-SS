//go:build windows

package ai

import (
	"errors"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var vault = syscall.NewLazyDLL("advapi32.dll")

// CREDENTIALW, generic local-machine persistence under the signed-in user.
type credential struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *byte
	persist, count  uint32
	attributes      uintptr
	alias, user     *uint16
}

func targetName(provider string) (*uint16, error) {
	if visionURLs[provider] == "" || provider == "ollama" {
		return nil, errors.New("unsupported API key provider")
	}
	return syscall.UTF16PtrFromString("PixelToStructure/Explain/" + provider)
}
func SaveVisionKey(provider, key string, remove bool) error {
	target, err := targetName(provider)
	if err != nil {
		return err
	}
	if remove {
		ok, _, e := vault.NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(target)), 1, 0)
		if ok == 0 && e != syscall.Errno(1168) {
			return e
		}
		return nil
	}
	key = strings.TrimSpace(key)
	if len(key) == 0 || len(key) > 2500 || strings.ContainsAny(key, "\r\n\x00") {
		return errors.New("invalid API key")
	}
	data := []byte(key)
	defer clear(data)
	user, _ := syscall.UTF16PtrFromString(provider)
	c := credential{kind: 1, target: target, user: user, persist: 2, size: uint32(len(data)), blob: &data[0]}
	ok, _, e := vault.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(c)
	if ok == 0 {
		return e
	}
	return nil
}
func VisionKey(provider string) (string, error) {
	if provider == "ollama" {
		return "", nil
	}
	target, err := targetName(provider)
	if err != nil {
		return "", err
	}
	var c *credential
	ok, _, _ := vault.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(target)), 1, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 {
		return "", errors.New("save an API key for " + provider + " in Settings")
	}
	defer vault.NewProc("CredFree").Call(uintptr(unsafe.Pointer(c)))
	return string(unsafe.Slice(c.blob, c.size)), nil
}
