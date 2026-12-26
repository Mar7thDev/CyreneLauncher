//go:build windows

package march7thhoneyService

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureDLLRefreshesSameSizeFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(dllStoragePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dllStoragePath, []byte("old DLL"), 0644); err != nil {
		t.Fatal(err)
	}

	const embeddedDLL = "new DLL"
	service := New([]byte(embeddedDLL), nil)
	path, err := service.ensureDLL()
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != embeddedDLL {
		t.Errorf("extracted DLL = %q, want %q", contents, embeddedDLL)
	}
}

func TestListenerExeFindsTheOwnerOfAPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if owner := listenerExe(uint16(listener.Addr().(*net.TCPAddr).Port)); !strings.EqualFold(owner, self) {
		t.Fatalf("owner = %q, want %q", owner, self)
	}
}
