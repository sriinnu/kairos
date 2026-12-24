package config

import (
	"testing"
	"unsafe"
)

// WinCred's blob fields follow two DWORDs, two pointers and a FILETIME.
// These assertions run at compile time on both Windows architectures.
var _ [16 + 2*unsafe.Sizeof(uintptr(0))]byte = [unsafe.Offsetof(windowsCredential{}.BlobSize)]byte{}
var _ [16 + 3*unsafe.Sizeof(uintptr(0))]byte = [unsafe.Offsetof(windowsCredential{}.Blob)]byte{}

func TestGenericCredentialBlob(t *testing.T) {
	for _, tc := range []struct {
		blob []byte
		want string
	}{
		{[]byte{'a', 0, 'b', 0}, "ab"},
		{[]byte{'a', 0, 0, 0}, "a"},
		{[]byte{1}, ""},
		{[]byte{'a', 0, 0, 0, 'b', 0}, ""},
		{[]byte{0, 0xd8}, ""},
		{make([]byte, 2562), ""},
	} {
		got, err := decodeCredential(&windowsCredential{Type: generic, Blob: &tc.blob[0], BlobSize: uint32(len(tc.blob))})
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Fatal("unexpected credential blob decoding result")
		}
	}
}
