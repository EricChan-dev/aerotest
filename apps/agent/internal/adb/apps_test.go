package adb

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestValidatePackageName(t *testing.T) {
	valid := []string{
		"com.example.app",
		"team.opay.pay.alpha",
		"org.aerotest_v2.client_01",
		"a.b",
		"A1.B2_c3.D4",
	}
	for _, pkg := range valid {
		if err := ValidatePackageName(pkg); err != nil {
			t.Fatalf("expected %q to be valid, got error: %v", pkg, err)
		}
	}

	invalid := []string{
		"",
		"android",
		".com.example",
		"com.example.",
		"com..example",
		"1com.example.app",
		"com.example.app; rm -rf /",
		"com.example.app|cat /etc/passwd",
		"com.example.app$(id)",
		"com.example.app`id`",
		"com.example.app\n",
		" com.example.app",
		"com.example-dash.app",
	}
	for _, pkg := range invalid {
		if err := ValidatePackageName(pkg); err == nil {
			t.Fatalf("expected %q to be rejected by ValidatePackageName", pkg)
		}
	}
}

func TestClient_ListPackages_SortingAndProcessFallback(t *testing.T) {
	t.Run("ps -A -o NAME with third-party and system sorting", func(t *testing.T) {
		srv := newMockADBServer(t)
		srv.SetShellOutput("pm list packages -3", "package:com.zeta.stopped\r\npackage:com.alpha.running\r\npackage:com.beta.subproc\r\n")
		srv.SetShellOutput("pm list packages -s", "package:com.android.settings\r\npackage:com.android.bluetooth\r\n")
		srv.SetShellOutput("ps -A -o NAME", "NAME\ninit\ncom.alpha.running\ncom.beta.subproc:push\ncom.android.settings\n")

		client := NewClientWithConfig(Config{Addr: srv.Addr()})

		// Third-party only
		thirdParty, err := client.ListPackages(context.Background(), "Qin2Pro1911000823", false)
		if err != nil {
			t.Fatalf("ListPackages(includeSystem=false) error: %v", err)
		}
		wantThird := []protocol.AppPackageInfo{
			{PackageName: "com.alpha.running", IsSystem: false, IsRunning: true},
			{PackageName: "com.beta.subproc", IsSystem: false, IsRunning: true},
			{PackageName: "com.zeta.stopped", IsSystem: false, IsRunning: false},
		}
		if len(thirdParty) != len(wantThird) {
			t.Fatalf("got %d packages, want %d: %+v", len(thirdParty), len(wantThird), thirdParty)
		}
		for i := range wantThird {
			if thirdParty[i] != wantThird[i] {
				t.Fatalf("thirdParty[%d] = %+v, want %+v", i, thirdParty[i], wantThird[i])
			}
		}

		// Including system apps
		allApps, err := client.ListPackages(context.Background(), "Qin2Pro1911000823", true)
		if err != nil {
			t.Fatalf("ListPackages(includeSystem=true) error: %v", err)
		}
		wantAll := []protocol.AppPackageInfo{
			{PackageName: "com.alpha.running", IsSystem: false, IsRunning: true},
			{PackageName: "com.beta.subproc", IsSystem: false, IsRunning: true},
			{PackageName: "com.zeta.stopped", IsSystem: false, IsRunning: false},
			{PackageName: "com.android.settings", IsSystem: true, IsRunning: true},
			{PackageName: "com.android.bluetooth", IsSystem: true, IsRunning: false},
		}
		if len(allApps) != len(wantAll) {
			t.Fatalf("got %d packages, want %d: %+v", len(allApps), len(wantAll), allApps)
		}
		for i := range wantAll {
			if allApps[i] != wantAll[i] {
				t.Fatalf("allApps[%d] = %+v, want %+v", i, allApps[i], wantAll[i])
			}
		}
	})

	t.Run("fallback to legacy ps when ps -A -o NAME is unsupported", func(t *testing.T) {
		srv := newMockADBServer(t)
		srv.SetShellOutput("pm list packages -3", "package:com.legacy.app\npackage:com.idle.app\n")
		srv.SetShellOutput("ps -A -o NAME", "ps: bad -A\n")
		srv.SetShellOutput("ps", "USER     PID   PPID  VSIZE  RSS   WCHAN    PC  NAME\nu0_a55   1234  301   120400 42100 0        0 S com.legacy.app\n")

		client := NewClientWithConfig(Config{Addr: srv.Addr()})
		apps, err := client.ListPackages(context.Background(), "Qin2Pro1911000823", false)
		if err != nil {
			t.Fatalf("ListPackages fallback ps error: %v", err)
		}
		if len(apps) != 2 || apps[0].PackageName != "com.legacy.app" || !apps[0].IsRunning || apps[1].IsRunning {
			t.Fatalf("unexpected fallback apps result: %+v", apps)
		}
	})
}

func TestClient_InstallAPK_SuccessAndFailureCleanup(t *testing.T) {
	tmpDir := t.TempDir()
	apkPath := filepath.Join(tmpDir, "demo.apk")
	apkData := bytes.Repeat([]byte("PK\x03\x04AEROTEST_APK"), 1024)
	if err := os.WriteFile(apkPath, apkData, 0o644); err != nil {
		t.Fatalf("write fake apk: %v", err)
	}

	t.Run("successful push, pm install, and tmp cleanup", func(t *testing.T) {
		srv := newMockADBServer(t)
		var (
			recMu               sync.Mutex
			installedRemotePath string
			removedRemotePath   string
		)
		srv.SetDefaultShellHandler(func(cmd string, conn net.Conn) {
			switch {
			case strings.HasPrefix(cmd, "pm install -r -t /data/local/tmp/aerotest-install-"):
				recMu.Lock()
				installedRemotePath = strings.TrimPrefix(cmd, "pm install -r -t ")
				recMu.Unlock()
				_, _ = conn.Write([]byte("Performing Streamed Install\nSuccess\n"))
			case strings.HasPrefix(cmd, "rm -f /data/local/tmp/aerotest-install-"):
				recMu.Lock()
				removedRemotePath = strings.TrimPrefix(cmd, "rm -f ")
				recMu.Unlock()
			}
		})

		client := NewClientWithConfig(Config{Addr: srv.Addr()})
		if err := client.InstallAPK(context.Background(), "Qin2Pro1911000823", apkPath); err != nil {
			t.Fatalf("InstallAPK() error: %v", err)
		}
		recMu.Lock()
		gotInstalled := installedRemotePath
		gotRemoved := removedRemotePath
		recMu.Unlock()
		if gotInstalled == "" || !strings.HasSuffix(gotInstalled, ".apk") {
			t.Fatalf("expected pm install on /data/local/tmp/aerotest-install-*.apk, got %q", gotInstalled)
		}
		if gotRemoved != gotInstalled {
			t.Fatalf("expected defer cleanup rm -f %q, got %q", gotInstalled, gotRemoved)
		}
		srv.mu.Lock()
		pushed, ok := srv.pushedFiles[gotInstalled]
		srv.mu.Unlock()
		if !ok || !bytes.Equal(pushed.Data, apkData) {
			t.Fatalf("pushed APK data mismatch (exists=%v)", ok)
		}
	})

	t.Run("pm install failure returns INSTALL_FAILED reason and still cleans up tmp apk", func(t *testing.T) {
		srv := newMockADBServer(t)
		var (
			recMu               sync.Mutex
			installedRemotePath string
			removedRemotePath   string
		)
		srv.SetDefaultShellHandler(func(cmd string, conn net.Conn) {
			switch {
			case strings.HasPrefix(cmd, "pm install -r -t /data/local/tmp/aerotest-install-"):
				recMu.Lock()
				installedRemotePath = strings.TrimPrefix(cmd, "pm install -r -t ")
				recMu.Unlock()
				_, _ = conn.Write([]byte("Failure [INSTALL_FAILED_VERSION_DOWNGRADE]\n"))
			case strings.HasPrefix(cmd, "rm -f /data/local/tmp/aerotest-install-"):
				recMu.Lock()
				removedRemotePath = strings.TrimPrefix(cmd, "rm -f ")
				recMu.Unlock()
			}
		})

		client := NewClientWithConfig(Config{Addr: srv.Addr()})
		err := client.InstallAPK(context.Background(), "Qin2Pro1911000823", apkPath)
		if err == nil || !strings.Contains(err.Error(), "INSTALL_FAILED_VERSION_DOWNGRADE") {
			t.Fatalf("expected INSTALL_FAILED_VERSION_DOWNGRADE error, got: %v", err)
		}
		recMu.Lock()
		gotInstalled := installedRemotePath
		gotRemoved := removedRemotePath
		recMu.Unlock()
		if gotRemoved == "" || gotRemoved != gotInstalled {
			t.Fatalf("expected rm -f cleanup even on failure: installed=%q removed=%q", gotInstalled, gotRemoved)
		}
	})
}

func TestClient_AppLifecycleActions(t *testing.T) {
	srv := newMockADBServer(t)
	srv.SetShellOutput(
		"cmd package resolve-activity --brief -c android.intent.category.LAUNCHER com.example.demo",
		"priority=0 preferredOrder=0 match=0x108000 specificIndex=-1 isDefault=true\ncom.example.demo/.MainActivity\n",
	)
	srv.SetShellOutput(
		"am start -W -n 'com.example.demo/.MainActivity'",
		"Starting: Intent { cmp=com.example.demo/.MainActivity }\nStatus: ok\n",
	)
	srv.SetShellOutput(
		"cmd package resolve-activity --brief -c android.intent.category.LAUNCHER com.example.inner",
		"com.example.inner/.HomeActivity$InnerLauncher\n",
	)
	srv.SetShellOutput(
		"am start -W -n 'com.example.inner/.HomeActivity$InnerLauncher'",
		"Starting: Intent { cmp=com.example.inner/.HomeActivity$InnerLauncher }\nStatus: ok\n",
	)
	srv.SetShellOutput(
		"cmd package resolve-activity --brief -c android.intent.category.LAUNCHER com.example.monkey",
		"No activity found\n",
	)
	srv.SetShellOutput(
		"monkey -p com.example.monkey -c android.intent.category.LAUNCHER 1",
		"Events injected: 1\n",
	)
	srv.SetShellOutput("am force-stop com.example.demo", "")
	srv.SetShellOutput("pm uninstall com.example.demo", "Success\n")
	srv.SetShellOutput("pm uninstall com.example.missing", "Failure [DELETE_FAILED_INTERNAL_ERROR]\n")

	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	if err := client.LaunchPackage(context.Background(), "Qin2Pro1911000823", "com.example.demo"); err != nil {
		t.Fatalf("LaunchPackage(resolve-activity -> am start) error: %v", err)
	}
	if err := client.LaunchPackage(context.Background(), "Qin2Pro1911000823", "com.example.inner"); err != nil {
		t.Fatalf("LaunchPackage(inner-class activity single-quoted) error: %v", err)
	}
	if err := client.LaunchPackage(context.Background(), "Qin2Pro1911000823", "com.example.monkey"); err != nil {
		t.Fatalf("LaunchPackage(monkey fallback) error: %v", err)
	}
	if err := client.ForceStopPackage(context.Background(), "Qin2Pro1911000823", "com.example.demo"); err != nil {
		t.Fatalf("ForceStopPackage error: %v", err)
	}
	if err := client.UninstallPackage(context.Background(), "Qin2Pro1911000823", "com.example.demo"); err != nil {
		t.Fatalf("UninstallPackage error: %v", err)
	}
	if err := client.UninstallPackage(context.Background(), "Qin2Pro1911000823", "com.example.missing"); err == nil || !strings.Contains(err.Error(), "DELETE_FAILED_INTERNAL_ERROR") {
		t.Fatalf("expected uninstall failure reason, got: %v", err)
	}

	// Verify shell metacharacters are rejected before sending any socket commands
	beforeCalls := len(srv.ShellCalls())
	if err := client.LaunchPackage(context.Background(), "Qin2Pro1911000823", "com.bad;reboot"); err == nil {
		t.Fatal("expected invalid package name error")
	}
	if err := client.ForceStopPackage(context.Background(), "Qin2Pro1911000823", "com.bad;reboot"); err == nil {
		t.Fatal("expected invalid package name error")
	}
	if err := client.UninstallPackage(context.Background(), "Qin2Pro1911000823", "com.bad;reboot"); err == nil {
		t.Fatal("expected invalid package name error")
	}
	if len(srv.ShellCalls()) != beforeCalls {
		t.Fatalf("expected zero ADB shell calls on invalid package names, got new calls: %v", srv.ShellCalls()[beforeCalls:])
	}
}

func TestApps_RealHardware_Qin2ProListPackages(t *testing.T) {
	probeConn, err := net.DialTimeout("tcp", DefaultServerAddr, 300*time.Millisecond)
	if err != nil {
		t.Skipf("local ADB server %s not running: %v", DefaultServerAddr, err)
	}
	_ = probeConn.Close()

	client := NewClientWithConfig(Config{Addr: DefaultServerAddr})
	devices, err := client.ListDevices(context.Background())
	if err != nil || devices["Qin2Pro1911000823"] != "device" {
		t.Skipf("Qin2Pro1911000823 not attached (devices=%v, err=%v)", devices, err)
	}

	start := time.Now()
	apps, err := client.ListPackages(context.Background(), "Qin2Pro1911000823", true)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ListPackages(Qin2Pro1911000823) error: %v", err)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("ListPackages took %s, want < 3s", elapsed)
	}
	if len(apps) == 0 {
		t.Fatal("expected non-empty package list on Qin 2 Pro")
	}
	var foundRunning bool
	for _, app := range apps {
		if app.IsRunning {
			foundRunning = true
			break
		}
	}
	if !foundRunning {
		t.Fatal("expected at least one running package on Qin 2 Pro")
	}
	t.Logf("Qin 2 Pro ListPackages returned %d apps in %s (first=%+v)", len(apps), elapsed, apps[0])
}
