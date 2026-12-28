//go:build windows

package credentials

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	crypt32              = syscall.NewLazyDLL("crypt32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect   = crypt32.NewProc("CryptUnprotectData")
	procLocalFree        = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func dpapiProtect(data []byte) ([]byte, error) {
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}

// SaveSecret encrypts a secret using Windows DPAPI and stores it in AppData.
func SaveSecret(appDataDir, name, plaintext string) error {
	enc, err := dpapiProtect([]byte(plaintext))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(appDataDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(appDataDir, name+".dpapi"), []byte(base64.StdEncoding.EncodeToString(enc)), 0600)
}

// LoadSecret decrypts a Windows DPAPI-protected secret from AppData.
func LoadSecret(appDataDir, name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(appDataDir, name+".dpapi"))
	if err != nil {
		return "", err
	}
	enc, err := base64.StdEncoding.DecodeString(string(raw))
	if err != nil {
		return "", err
	}
	dec, err := dpapiUnprotect(enc)
	if err != nil {
		return "", err
	}
	return string(dec), nil
}
