//go:build windows

package secrets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const dpapiKeyFilename = "master.key.dpapi"

func loadOrCreateMasterKey(dataDir string) ([]byte, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create secrets dir: %w", err)
	}
	path := filepath.Join(dataDir, dpapiKeyFilename)

	raw, err := os.ReadFile(path)
	if err == nil {
		return dpapiUnprotect(raw)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read dpapi master key: %w", err)
	}

	key, err := generateRandomMasterKey()
	if err != nil {
		return nil, err
	}
	protected, err := dpapiProtect(key)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, protected, 0o600); err != nil {
		return nil, fmt.Errorf("write dpapi master key: %w", err)
	}
	return key, nil
}

func dpapiProtect(data []byte) ([]byte, error) {
	in := bytesToBlob(data)
	var out windows.DataBlob
	// CRYPTPROTECT_UI_FORBIDDEN ensures headless Windows Service operation never prompts.
	err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, fmt.Errorf("dpapi CryptProtectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return blobToBytes(out), nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	in := bytesToBlob(data)
	var out windows.DataBlob
	err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	if err != nil {
		return nil, fmt.Errorf("dpapi CryptUnprotectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return blobToBytes(out), nil
}

func bytesToBlob(b []byte) windows.DataBlob {
	if len(b) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{
		Size: uint32(len(b)),
		Data: &b[0],
	}
}

func blobToBytes(blob windows.DataBlob) []byte {
	if blob.Size == 0 || blob.Data == nil {
		return nil
	}
	src := unsafe.Slice(blob.Data, blob.Size)
	out := make([]byte, len(src))
	copy(out, src)
	return out
}
