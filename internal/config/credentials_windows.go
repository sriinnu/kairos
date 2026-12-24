package config

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 CREDENTIALW (only the fields through CredentialBlob are needed).
type windowsCredential struct {
	Flags, Type uint32
	TargetName  *uint16
	Comment     *uint16
	LastWritten windows.Filetime
	BlobSize    uint32
	Blob        *byte
}

const generic = 1 // CRED_TYPE_GENERIC

func readStoreKey(provider AIProvider) (string, error) {
	if APIKeyEnv(provider) == "" {
		return "", fmt.Errorf("unsupported provider")
	}
	target, err := windows.UTF16PtrFromString(credentialService + "/" + string(provider))
	if err != nil {
		return "", fmt.Errorf("invalid Kairos credential target")
	}
	advapi := windows.NewLazySystemDLL("advapi32.dll")
	read := advapi.NewProc("CredReadW")
	free := advapi.NewProc("CredFree")
	if read.Find() != nil || free.Find() != nil {
		return "", fmt.Errorf("Windows Credential Manager unavailable")
	}

	var credential *windowsCredential
	ok, _, _ := read.Call(uintptr(unsafe.Pointer(target)), generic, 0,
		uintptr(unsafe.Pointer(&credential)))
	if ok == 0 || credential == nil {
		return "", fmt.Errorf("Kairos Credential Manager entry unavailable")
	}
	defer free.Call(uintptr(unsafe.Pointer(credential)))
	return decodeCredential(credential)
}

func decodeCredential(credential *windowsCredential) (string, error) {
	// Provision with the Generic Credentials UI, which stores the password as
	// UTF-16LE. Reject malformed or unexpectedly large data.
	if credential.Type != generic || credential.Blob == nil || credential.BlobSize == 0 ||
		credential.BlobSize%2 != 0 || credential.BlobSize > 2560 {
		return "", fmt.Errorf("invalid Kairos credential data")
	}
	blob := unsafe.Slice(credential.Blob, int(credential.BlobSize))
	defer clear(blob)
	text := make([]uint16, len(blob)/2)
	defer clear(text)
	for i := range text {
		text[i] = binary.LittleEndian.Uint16(blob[2*i:])
		if text[i] == 0 && i < len(text)-1 {
			return "", fmt.Errorf("invalid Kairos credential encoding")
		}
	}
	value := windows.UTF16ToString(text)
	if strings.ContainsRune(value, '\uFFFD') {
		return "", fmt.Errorf("invalid Kairos credential encoding")
	}
	return value, nil
}
