//go:build windows

// Package march7thhoneyService is the Wails-exposed service for the
// March7thHoney launch mode.
//
// Flow:
//  1. A local HTTPS MITM proxy is started on a random loopback port. It
//     intercepts miHoYo-domain traffic and forwards it to the configured
//     private server.
//  2. The proxy root CA is installed in the Windows trusted root store so
//     the game accepts the MITM TLS certificates.
//  3. The game is launched suspended via CreateProcessW. CyreneHook.dll
//     (in-process hook DLL — RSA key replacement, WebView URL redirect,
//     and WinHTTP/WinINet proxy redirect) is injected via LoadLibraryW.
//     The local proxy port is passed in via the CYRENE_PROXY environment
//     variable, which the DLL also mirrors into HTTP_PROXY / HTTPS_PROXY
//     so libcurl-based code paths route through the same MITM proxy.
//  4. The main thread is resumed and we wait on the raw process handle —
//     when the game exits, the proxy is stopped and "game:exit" is emitted.
package march7thhoneyService

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	accountService "cyrene-launcher/internal/account-service"
	"cyrene-launcher/pkg/constant"
	"cyrene-launcher/pkg/injector"
	patchproxy "cyrene-launcher/pkg/patch-proxy"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	dllStoragePath  = "./patch/CyreneHook.dll"
	ec2bStoragePath = "./patch/ClientSecretKey.bin"
	envProxyKey     = "CYRENE_PROXY"
	envEc2bKey      = "CYRENE_EC2B_FILE"
	envWebTargetKey = "CYRENE_WEB_TARGET"
)

// March7thHoneyService is constructed via New so the embedded CyreneHook.dll
// bytes can be supplied from main.
type March7thHoneyService struct {
	dllBytes []byte
	acct     *accountService.AccountService
}

// New supplies the embedded hook DLL and the account service used to pass
// login credentials to the local server.
func New(dllBytes []byte, acct *accountService.AccountService) *March7thHoneyService {
	return &March7thHoneyService{dllBytes: dllBytes, acct: acct}
}

// Start launches gamePath with the local proxy + CyreneHook injection.
//
// targetURL is the selected channel's server base URL (e.g. "https://server.march7th.cc").
// An empty string uses constant.DefaultPatchTargetURL.
//
// preferredPort is the loopback port the proxy tries to bind. 0 (or an
// unavailable port) falls back to a random free port.
//
// Returns (true, "") on success, (false, errMsg) on failure.
func (m *March7thHoneyService) Start(gamePath, targetURL string, preferredPort int, opts patchproxy.PatchOptions) (bool, string) {
	if targetURL == "" {
		targetURL = constant.DefaultPatchTargetURL
	}

	dllPath, err := m.ensureDLL()
	if err != nil {
		return false, err.Error()
	}

	proxy, err := patchproxy.New(targetURL, opts)
	if err != nil {
		return false, "proxy init: " + err.Error()
	}

	// Hand-off path for the Ec2b key: the proxy captures it from query_gateway
	// and the injected DLL's game relay reads it back (the DLL can't see the
	// MITM'd HTTP). Absolute + env-passed so it is independent of the game dir.
	ec2bPath, err := filepath.Abs(ec2bStoragePath)
	if err != nil {
		return false, "resolve ec2b path: " + err.Error()
	}
	_ = os.Remove(ec2bPath) // drop any stale key from a previous run
	proxy.SetEc2bFile(ec2bPath)

	// Best-effort: install the CA cert. Non-fatal — the cert may already be
	// trusted from a previous session, or certutil might not be on PATH.
	_ = proxy.CA().InstallTrust()

	port, err := proxy.Start(preferredPort)
	if err != nil {
		return false, "proxy start: " + err.Error()
	}

	env := map[string]string{
		envProxyKey: fmt.Sprintf("127.0.0.1:%d", port),
		envEc2bKey:  ec2bPath,
		// In-game register/webview redirect target: the patch rewrites the SDK
		// webview URL to this base so the page loads from the configured server
		// during remote play (instead of the build-time local default).
		envWebTargetKey: targetURL,
	}

	proc, err := injector.Launch(gamePath, dllPath, env)
	if err != nil {
		proxy.Stop()
		return false, "launch game: " + err.Error()
	}

	go func() {
		proc.Wait()
		proc.Close()
		proxy.Stop()
		application.Get().Event.Emit("game:exit")
	}()

	return true, ""
}

// ensureDLL refreshes the extracted DLL when its contents differ from the
// embedded DLL and returns its absolute path.
func (m *March7thHoneyService) ensureDLL() (string, error) {
	if len(m.dllBytes) == 0 {
		name := filepath.Base(dllStoragePath)
		return "", fmt.Errorf("%s is missing from this build — place a compiled DLL at assets/%s and rebuild", name, name)
	}

	abs, err := filepath.Abs(dllStoragePath)
	if err != nil {
		return "", fmt.Errorf("resolve dll path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		return "", fmt.Errorf("mkdir patch dir: %w", err)
	}

	if contents, err := os.ReadFile(abs); err == nil && bytes.Equal(contents, m.dllBytes) {
		return abs, nil
	}
	if err := os.WriteFile(abs, m.dllBytes, 0644); err != nil {
		return "", fmt.Errorf("write dll: %w", err)
	}
	return abs, nil
}

// localServerStartTimeout covers a slow disk or CPU: the server opens its port only after loading all game data.
const localServerStartTimeout = 5 * time.Minute

// StartLocalServer launches the selected local server ("test" | "prod") in its
// own console. A March7thHoney server already listening on the local port counts
// as started, unless it is the other channel's: that one serves another client version.
func (m *March7thHoneyService) StartLocalServer(mode string) (bool, string) {
	_, exe, ok := localServerPaths(mode)
	if !ok {
		return false, "invalid_local_server_mode"
	}
	exePath, err := filepath.Abs(exe)
	if err != nil {
		return false, "resolve server path: " + err.Error()
	}

	if portOpen(constant.LocalServerProbeAddr) {
		otherMode := constant.LocalServerProdMode
		if mode == constant.LocalServerProdMode {
			otherMode = constant.LocalServerTestMode
		}
		_, otherExe, _ := localServerPaths(otherMode)
		owner := listenerExe(constant.LocalServerPort)
		if otherPath, err := filepath.Abs(otherExe); err == nil && strings.EqualFold(owner, otherPath) {
			return false, "other_channel_running"
		}
		if !strings.EqualFold(owner, exePath) && !isDispatchServer(constant.LocalTargetURL) {
			return false, "port_in_use:" + owner
		}
		return true, "" // already running
	}

	if info, statErr := os.Stat(exePath); statErr != nil {
		return false, "server_not_found"
	} else if info.IsDir() {
		return false, "server path is a directory: " + exePath
	}

	env := map[string]string{}
	// The account system may be off: without a launcher login token the server
	// starts in its standalone mode and handles activation itself.
	if m.acct != nil {
		if token := m.acct.ServerToken(); token != "" {
			env["M7H_ACTIVATION_TOKEN"] = token
			env["M7H_LAUNCHER_MODE"] = "1"
			if id := m.acct.DeviceID(); id != "" {
				env["M7H_DEVICE_ID"] = id
			}
		}
	}
	proc, err := injector.LaunchConsole(exePath, env)
	if err != nil {
		return false, "start server: " + err.Error()
	}
	defer proc.Close()

	for deadline := time.Now().Add(localServerStartTimeout); time.Now().Before(deadline); {
		if portOpen(constant.LocalServerProbeAddr) {
			return true, ""
		}
		if proc.WaitTimeout(500 * time.Millisecond) {
			return false, "server_exited"
		}
	}
	return false, "server_not_ready"
}

// IsLocalServerRunning reports whether the local server is up.
func (m *March7thHoneyService) IsLocalServerRunning() bool {
	return portOpen(constant.LocalServerProbeAddr)
}

// OpenLocalServerFolder opens the selected local-server folder.
func (m *March7thHoneyService) OpenLocalServerFolder(mode string) (bool, string) {
	dirPath, _, ok := localServerPaths(mode)
	if !ok {
		return false, "invalid_local_server_mode"
	}
	dir, err := filepath.Abs(dirPath)
	if err != nil {
		return false, "resolve server folder: " + err.Error()
	}
	info, statErr := os.Stat(dir)
	if statErr != nil || !info.IsDir() {
		return false, "server_folder_missing"
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		return false, "server_folder_missing"
	}
	if len(entries) == 0 {
		return false, "server_folder_empty"
	}
	application.Get().Browser.OpenURL("file:///" + filepath.ToSlash(dir))
	return true, ""
}

func localServerPaths(mode string) (dir string, exe string, ok bool) {
	switch mode {
	case constant.LocalServerTestMode:
		return constant.LocalServerTestDir, constant.LocalServerTestExe, true
	case constant.LocalServerProdMode:
		return constant.LocalServerProdDir, constant.LocalServerProdExe, true
	default:
		return "", "", false
	}
}

// portOpen reports whether something is accepting TCP connections on addr.
func portOpen(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// isDispatchServer reports whether baseURL answers like a game server rather than an unrelated program.
func isDispatchServer(baseURL string) bool {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(baseURL + "/query_dispatch")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
