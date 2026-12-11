package adb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/deps"
)

// mockADBServer simulates the ADB 5037 Smart Socket & SYNC daemon in-process.
type mockADBServer struct {
	t        *testing.T
	ln       net.Listener
	wg       sync.WaitGroup
	mu       sync.Mutex
	closed   bool
	devices  string
	trackChs []chan string

	shellHandlers       map[string]func(conn net.Conn)
	defaultShellHandler func(cmd string, conn net.Conn)
	shellCalls          []string
	forwards            map[int]string
	pushedFiles         map[string]pushedFileRecord
	failNextSync        string
}

type pushedFileRecord struct {
	Mode  uint32
	Mtime uint32
	Data  []byte
}

func newMockADBServer(t *testing.T) *mockADBServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock 5037: %v", err)
	}
	s := &mockADBServer{
		t:             t,
		ln:            ln,
		devices:       "Qin2Pro1911000823\tdevice\n",
		shellHandlers: make(map[string]func(conn net.Conn)),
		forwards:      make(map[int]string),
		pushedFiles:   make(map[string]pushedFileRecord),
	}
	s.wg.Add(1)
	go s.acceptLoop()
	t.Cleanup(s.Close)
	return s
}

func (s *mockADBServer) Addr() string {
	return s.ln.Addr().String()
}

func (s *mockADBServer) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	for _, ch := range s.trackChs {
		close(ch)
	}
	s.trackChs = nil
	_ = s.ln.Close()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *mockADBServer) SetShellOutput(cmd, out string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shellHandlers[cmd] = func(conn net.Conn) {
		_, _ = conn.Write([]byte(out))
	}
}

func (s *mockADBServer) SetShellHandler(cmd string, fn func(conn net.Conn)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shellHandlers[cmd] = fn
}

func (s *mockADBServer) SetDefaultShellHandler(fn func(cmd string, conn net.Conn)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaultShellHandler = fn
}

func (s *mockADBServer) ShellCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.shellCalls))
	copy(out, s.shellCalls)
	return out
}

func (s *mockADBServer) BroadcastDevices(payload string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = payload
	for _, ch := range s.trackChs {
		select {
		case ch <- payload:
		default:
		}
	}
}

func (s *mockADBServer) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer c.Close()
			s.handleConn(c)
		}(conn)
	}
}

func readMockPacket(r io.Reader) (string, error) {
	var lenHex [4]byte
	if _, err := io.ReadFull(r, lenHex[:]); err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(string(lenHex[:]), 16, 32)
	if err != nil {
		return "", err
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func writeMockFail(w io.Writer, msg string) {
	_, _ = fmt.Fprintf(w, "FAIL%04x%s", len(msg), msg)
}

func writeMockPayload(w io.Writer, payload string) error {
	_, err := fmt.Fprintf(w, "%04x%s", len(payload), payload)
	return err
}

func (s *mockADBServer) handleConn(conn net.Conn) {
	cmd, err := readMockPacket(conn)
	if err != nil {
		return
	}

	switch {
	case cmd == "host:devices":
		s.mu.Lock()
		payload := s.devices
		s.mu.Unlock()
		_, _ = conn.Write([]byte("OKAY"))
		_ = writeMockPayload(conn, payload)

	case cmd == "host:track-devices":
		ch := make(chan string, 16)
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		initial := s.devices
		s.trackChs = append(s.trackChs, ch)
		s.mu.Unlock()

		if _, err := conn.Write([]byte("OKAY")); err != nil {
			return
		}
		// Fragment initial packet across two writes to verify framing resilience against TCP split packets.
		firstFrame := fmt.Sprintf("%04x%s", len(initial), initial)
		if len(firstFrame) > 3 {
			_, _ = conn.Write([]byte(firstFrame[:3]))
			time.Sleep(5 * time.Millisecond)
			_, _ = conn.Write([]byte(firstFrame[3:]))
		} else {
			_, _ = conn.Write([]byte(firstFrame))
		}

		for update := range ch {
			if err := writeMockPayload(conn, update); err != nil {
				return
			}
		}

	case strings.HasPrefix(cmd, "host-serial:"):
		// Format: host-serial:<serial>:forward:tcp:<port>;localabstract:<name>
		//     or: host-serial:<serial>:killforward:tcp:<port>
		rest := strings.TrimPrefix(cmd, "host-serial:")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 {
			writeMockFail(conn, "malformed host-serial request")
			return
		}
		serial, action := parts[0], parts[1]
		if serial == "missing-device" {
			writeMockFail(conn, fmt.Sprintf("device '%s' not found", serial))
			return
		}
		if strings.HasPrefix(action, "forward:") {
			spec := strings.TrimPrefix(action, "forward:")
			semi := strings.SplitN(spec, ";", 2)
			if len(semi) != 2 || !strings.HasPrefix(semi[0], "tcp:") || !strings.HasPrefix(semi[1], "localabstract:") {
				writeMockFail(conn, "invalid forward spec")
				return
			}
			port, err := strconv.Atoi(strings.TrimPrefix(semi[0], "tcp:"))
			if err != nil || port <= 0 {
				writeMockFail(conn, "invalid port")
				return
			}
			s.mu.Lock()
			s.forwards[port] = strings.TrimPrefix(semi[1], "localabstract:")
			s.mu.Unlock()
			// Mirror real ADB 1.0.41 double-OKAY + port response.
			portStr := strconv.Itoa(port)
			_, _ = fmt.Fprintf(conn, "OKAYOKAY%04x%s", len(portStr), portStr)
			return
		}
		if strings.HasPrefix(action, "killforward:tcp:") {
			port, err := strconv.Atoi(strings.TrimPrefix(action, "killforward:tcp:"))
			if err != nil {
				writeMockFail(conn, "invalid port")
				return
			}
			s.mu.Lock()
			_, exists := s.forwards[port]
			delete(s.forwards, port)
			s.mu.Unlock()
			if !exists {
				writeMockFail(conn, fmt.Sprintf("listener 'tcp:%d' not found", port))
				return
			}
			_, _ = conn.Write([]byte("OKAYOKAY"))
			return
		}
		writeMockFail(conn, "unsupported host-serial command")

	case strings.HasPrefix(cmd, "host:transport:"):
		serial := strings.TrimPrefix(cmd, "host:transport:")
		if serial == "missing-device" {
			writeMockFail(conn, fmt.Sprintf("device '%s' not found", serial))
			return
		}
		if _, err := conn.Write([]byte("OKAY")); err != nil {
			return
		}

		svcCmd, err := readMockPacket(conn)
		if err != nil {
			return
		}
		switch {
		case strings.HasPrefix(svcCmd, "shell:"):
			shellLine := strings.TrimPrefix(svcCmd, "shell:")
			s.mu.Lock()
			s.shellCalls = append(s.shellCalls, shellLine)
			handler, ok := s.shellHandlers[shellLine]
			defHandler := s.defaultShellHandler
			s.mu.Unlock()
			if _, err := conn.Write([]byte("OKAY")); err != nil {
				return
			}
			if ok {
				handler(conn)
			} else if defHandler != nil {
				defHandler(shellLine, conn)
			}
		case svcCmd == "sync:":
			if _, err := conn.Write([]byte("OKAY")); err != nil {
				return
			}
			s.handleSync(conn)
		case strings.HasPrefix(svcCmd, "localabstract:"):
			if _, err := conn.Write([]byte("OKAY")); err != nil {
				return
			}
			_, _ = conn.Write([]byte("SCRCPY_DUMMY_OK"))
		default:
			writeMockFail(conn, "unknown service: "+svcCmd)
		}

	default:
		writeMockFail(conn, "unknown command: "+cmd)
	}
}

func (s *mockADBServer) handleSync(conn net.Conn) {
	var hdr [8]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return
	}
	if string(hdr[:4]) != "SEND" {
		return
	}
	specLen := binary.LittleEndian.Uint32(hdr[4:8])
	specBuf := make([]byte, specLen)
	if _, err := io.ReadFull(conn, specBuf); err != nil {
		return
	}
	spec := string(specBuf)
	commaIdx := strings.LastIndex(spec, ",")
	if commaIdx <= 0 {
		s.writeSyncFail(conn, "invalid SEND spec")
		return
	}
	remotePath := spec[:commaIdx]
	mode64, err := strconv.ParseUint(spec[commaIdx+1:], 10, 32)
	if err != nil {
		s.writeSyncFail(conn, "invalid decimal mode")
		return
	}

	var fileBuf bytes.Buffer
	var mtime uint32
	for {
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return
		}
		tag := string(hdr[:4])
		arg := binary.LittleEndian.Uint32(hdr[4:8])
		if tag == "DATA" {
			if arg > 64*1024 {
				s.writeSyncFail(conn, "oversize DATA chunk")
				return
			}
			chunk := make([]byte, arg)
			if _, err := io.ReadFull(conn, chunk); err != nil {
				return
			}
			fileBuf.Write(chunk)
		} else if tag == "DONE" {
			mtime = arg
			break
		} else {
			s.writeSyncFail(conn, "unexpected sync tag: "+tag)
			return
		}
	}

	s.mu.Lock()
	failMsg := s.failNextSync
	s.failNextSync = ""
	s.mu.Unlock()
	if failMsg != "" {
		s.writeSyncFail(conn, failMsg)
		return
	}

	s.mu.Lock()
	s.pushedFiles[remotePath] = pushedFileRecord{
		Mode:  uint32(mode64),
		Mtime: mtime,
		Data:  fileBuf.Bytes(),
	}
	s.mu.Unlock()

	var resp [8]byte
	copy(resp[:4], "OKAY")
	binary.LittleEndian.PutUint32(resp[4:8], 0)
	_, _ = conn.Write(resp[:])
}

func (s *mockADBServer) writeSyncFail(conn net.Conn, msg string) {
	var hdr [8]byte
	copy(hdr[:4], "FAIL")
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(msg)))
	_, _ = conn.Write(hdr[:])
	_, _ = conn.Write([]byte(msg))
}

func TestClient_ListDevicesAndFailParsing(t *testing.T) {
	srv := newMockADBServer(t)
	srv.BroadcastDevices("Qin2Pro1911000823\tdevice\nemulator-5554\toffline\n")

	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	devices, err := client.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices() error: %v", err)
	}
	if len(devices) != 2 || devices["Qin2Pro1911000823"] != "device" || devices["emulator-5554"] != "offline" {
		t.Fatalf("unexpected devices map: %#v", devices)
	}

	// Verify FAIL error parsing on missing device transport
	_, err = client.ShellCommand(context.Background(), "missing-device", "echo hi")
	if err == nil || !strings.Contains(err.Error(), "device 'missing-device' not found") {
		t.Fatalf("expected structured FAIL error message, got: %v", err)
	}

	// Verify AEROTEST_ADB_SERVER_ADDR env fallback & DialDeviceService
	t.Setenv("AEROTEST_ADB_SERVER_ADDR", srv.Addr())
	envClient := NewClient(nil)
	if envClient.Addr() != srv.Addr() {
		t.Fatalf("envClient.Addr() = %q, want %q", envClient.Addr(), srv.Addr())
	}
	svcConn, err := envClient.DialDeviceService(context.Background(), "Qin2Pro1911000823", "localabstract:scrcpy_test")
	if err != nil {
		t.Fatalf("DialDeviceService() error: %v", err)
	}
	defer svcConn.Close()
	payload, err := io.ReadAll(svcConn)
	if err != nil || string(payload) != "SCRCPY_DUMMY_OK" {
		t.Fatalf("DialDeviceService payload = %q, err = %v", string(payload), err)
	}
}

func TestClient_TrackDevicesHotplugAndCancel(t *testing.T) {
	srv := newMockADBServer(t)
	srv.BroadcastDevices("Qin2Pro1911000823\tdevice\n")

	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updates := make(chan map[string]string, 8)
	errCh := make(chan error, 1)
	go func() {
		errCh <- client.TrackDevices(ctx, func(devices map[string]string) {
			updates <- devices
		})
	}()

	waitSnapshot := func() map[string]string {
		t.Helper()
		select {
		case snap := <-updates:
			return snap
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for TrackDevices update")
			return nil
		}
	}

	// 1. Initial fragmented snapshot
	snap1 := waitSnapshot()
	if snap1["Qin2Pro1911000823"] != "device" {
		t.Fatalf("initial snapshot = %#v", snap1)
	}

	// 2. Second device plugged in
	srv.BroadcastDevices("Qin2Pro1911000823\tdevice\nPixel7Pro\tdevice\n")
	snap2 := waitSnapshot()
	if snap2["Pixel7Pro"] != "device" || len(snap2) != 2 {
		t.Fatalf("hotplug snapshot = %#v", snap2)
	}

	// 3. First device unplugged
	srv.BroadcastDevices("")
	snap3 := waitSnapshot()
	if len(snap3) != 0 {
		t.Fatalf("all-unplugged snapshot = %#v, want empty", snap3)
	}

	// 4. Context cancel closes stream and returns nil cleanly
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("TrackDevices() on canceled ctx returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TrackDevices() did not exit promptly after ctx cancellation")
	}

	// 5. Context DeadlineExceeded must NOT be swallowed as nil
	dlCtx, dlCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer dlCancel()
	dlErr := client.TrackDevices(dlCtx, nil)
	if !errors.Is(dlErr, context.DeadlineExceeded) {
		t.Fatalf("TrackDevices() on expired deadline returned %v, want context.DeadlineExceeded", dlErr)
	}
}

func TestClient_InspectDevice_Qin2ProAndOverrideSize(t *testing.T) {
	srv := newMockADBServer(t)
	srv.SetShellOutput("getprop ro.product.brand", "Qin\r\n")
	srv.SetShellOutput("getprop ro.product.model", "Qin 2 Pro\r\n")
	srv.SetShellOutput("getprop ro.build.version.release", "9\n")
	srv.SetShellOutput("getprop ro.build.version.sdk", "28\n")
	srv.SetShellOutput("getprop ro.product.cpu.abi", "arm64-v8a\n")
	srv.SetShellOutput("wm size", "Physical size: 576x1440\n")
	srv.SetShellOutput("dumpsys battery", "Current Battery Service state:\n  USB powered: true\n  scale: 100\n  level: 85\n")

	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	snap, err := client.InspectDevice(context.Background(), "Qin2Pro1911000823")
	if err != nil {
		t.Fatalf("InspectDevice() error: %v", err)
	}
	if snap.Serial != "Qin2Pro1911000823" ||
		snap.Brand != "Qin" ||
		snap.Model != "Qin 2 Pro" ||
		snap.AndroidVersion != "9" ||
		snap.SDKInt != 28 ||
		snap.ABI != "arm64-v8a" ||
		snap.Width != 576 ||
		snap.Height != 1440 ||
		snap.Battery != 85 {
		t.Fatalf("unexpected Qin 2 Pro snapshot: %+v", snap)
	}

	// Verify Override size takes precedence when active on device
	srv.SetShellOutput("wm size", "Physical size: 1080x2400\nOverride size: 720x1600\n")
	snapOverride, err := client.InspectDevice(context.Background(), "Qin2Pro1911000823")
	if err != nil {
		t.Fatalf("InspectDevice() override error: %v", err)
	}
	if snapOverride.Width != 720 || snapOverride.Height != 1600 {
		t.Fatalf("expected override size 720x1600, got %dx%d", snapOverride.Width, snapOverride.Height)
	}
	if snapOverride.OSVersion != "Android 9" || snapOverride.IsHarmonyOS() {
		t.Fatalf("expected OSVersion='Android 9' and IsHarmonyOS=false, got OSVersion=%q", snapOverride.OSVersion)
	}

	// Verify HarmonyOS 2.0-4.2 dual-framework detection via hw_sc.build.platform.version / ro.build.version.harmony
	srv.SetShellOutput("getprop ro.product.brand", "HUAWEI\n")
	srv.SetShellOutput("getprop ro.product.model", "NOH-AN00\n")
	srv.SetShellOutput("getprop ro.build.version.release", "12\n")
	srv.SetShellOutput("getprop ro.build.version.sdk", "31\n")
	srv.SetShellOutput("getprop hw_sc.build.platform.version", "4.2.0\n")
	hmSnap, err := client.InspectDevice(context.Background(), "HUAWEI_MATE40_PRO")
	if err != nil {
		t.Fatalf("InspectDevice(HarmonyOS 4.2) error: %v", err)
	}
	if hmSnap.OSVersion != "HarmonyOS 4.2.0" || hmSnap.EffectivePlatform() != "android" || !hmSnap.IsHarmonyOS() {
		t.Fatalf("unexpected HarmonyOS 4.2 dual-framework snapshot: %+v", hmSnap)
	}
}

func TestClient_CommandHangTimeoutIsolation(t *testing.T) {
	srv := newMockADBServer(t)
	srv.SetShellOutput("getprop ro.product.brand", "Qin\n")
	srv.SetShellHandler("getprop ro.product.model", func(conn net.Conn) {
		// Simulate wedged adbd hanging forever without closing socket
		buf := make([]byte, 1)
		_, _ = conn.Read(buf)
	})

	client := NewClientWithConfig(Config{
		Addr:           srv.Addr(),
		CommandTimeout: 120 * time.Millisecond,
	})

	start := time.Now()
	_, err := client.InspectDevice(context.Background(), "Qin2Pro1911000823")
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected errors.Is(err, context.DeadlineExceeded), got: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout isolation took too long: %v", elapsed)
	}

	// Confirm default timeout constant is 3s
	defaultClient := NewClient(nil)
	if defaultClient.commandTimeout() != 3*time.Second {
		t.Fatalf("default commandTimeout = %v, want 3s", defaultClient.commandTimeout())
	}
}

func TestClient_ForwardRemoveAndOpenShellStream(t *testing.T) {
	srv := newMockADBServer(t)
	srv.SetShellHandler("logcat -v brief", func(conn net.Conn) {
		_, _ = conn.Write([]byte("I/ActivityManager: Displayed MainActivity\n"))
		buf := make([]byte, 16)
		_, _ = conn.Read(buf)
	})

	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	// Forward & RemoveForward
	if err := client.ForwardLocalAbstract(context.Background(), "Qin2Pro1911000823", 27183, "scrcpy_1a2b3c"); err != nil {
		t.Fatalf("ForwardLocalAbstract() error: %v", err)
	}
	srv.mu.Lock()
	gotAbstract := srv.forwards[27183]
	srv.mu.Unlock()
	if gotAbstract != "scrcpy_1a2b3c" {
		t.Fatalf("recorded forward = %q, want scrcpy_1a2b3c", gotAbstract)
	}

	if err := client.RemoveForward(context.Background(), "Qin2Pro1911000823", 27183); err != nil {
		t.Fatalf("RemoveForward() error: %v", err)
	}
	// Removing again triggers FAIL from daemon
	if err := client.RemoveForward(context.Background(), "Qin2Pro1911000823", 27183); err == nil {
		t.Fatal("expected error removing non-existent forward")
	}

	// OpenShellStream live read & automatic close on ctx cancel
	streamCtx, cancel := context.WithCancel(context.Background())
	streamConn, err := client.OpenShellStream(streamCtx, "Qin2Pro1911000823", "logcat -v brief")
	if err != nil {
		t.Fatalf("OpenShellStream() error: %v", err)
	}
	buf := make([]byte, 128)
	n, err := streamConn.Read(buf)
	if err != nil {
		t.Fatalf("read OpenShellStream: %v", err)
	}
	if !strings.Contains(string(buf[:n]), "Displayed MainActivity") {
		t.Fatalf("unexpected stream output: %q", string(buf[:n]))
	}

	cancel()
	_ = streamConn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := streamConn.Read(buf); err == nil {
		t.Fatal("expected streamConn.Read to fail once streamCtx was canceled")
	}
}

func TestClient_PushFile_SyncProtocolMultiChunk(t *testing.T) {
	srv := newMockADBServer(t)
	client := NewClientWithConfig(Config{Addr: srv.Addr()})

	// Push actual 70KB embedded scrcpy-server-v2.7.jar (> 64KB, spans 2 SYNC DATA chunks!)
	depsMgr := deps.NewManagerWithConfig(deps.Config{HomeDir: t.TempDir()})
	jarPath, err := depsMgr.ResolveScrcpyServer()
	if err != nil {
		t.Fatalf("ResolveScrcpyServer(): %v", err)
	}
	expectedBytes, err := os.ReadFile(jarPath)
	if err != nil {
		t.Fatalf("read local jar: %v", err)
	}
	if len(expectedBytes) <= 64*1024 {
		t.Fatalf("expected scrcpy-server jar > 64KB to exercise multi-chunk SYNC, got %d bytes", len(expectedBytes))
	}

	remotePath := "/data/local/tmp/aerotest-scrcpy-server.jar"
	if err := client.PushFile(context.Background(), "Qin2Pro1911000823", jarPath, remotePath, 0o644); err != nil {
		t.Fatalf("PushFile() error: %v", err)
	}

	srv.mu.Lock()
	rec, ok := srv.pushedFiles[remotePath]
	srv.mu.Unlock()
	if !ok {
		t.Fatalf("remote file %q not recorded by mock sync server", remotePath)
	}
	if !bytes.Equal(rec.Data, expectedBytes) {
		t.Fatalf("pushed bytes mismatch: got %d bytes, want %d bytes", len(rec.Data), len(expectedBytes))
	}
	if rec.Mode&0o777 != 0o644 {
		t.Fatalf("pushed mode = %#o, want 0644 permission bits", rec.Mode)
	}
	if rec.Mtime == 0 {
		t.Fatal("expected non-zero mtime in DONE packet")
	}

	// Test SYNC FAIL propagation
	srv.mu.Lock()
	srv.failNextSync = "No space left on device"
	srv.mu.Unlock()
	err = client.PushFile(context.Background(), "Qin2Pro1911000823", jarPath, remotePath, 0o644)
	if err == nil || !strings.Contains(err.Error(), "No space left on device") {
		t.Fatalf("expected SYNC FAIL message, got: %v", err)
	}
}

func TestClient_AutoStartServerOnLocalConnectionRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script mock adb test runs on darwin/linux")
	}

	// Reserve and immediately release a local port so dialing it yields ECONNREFUSED.
	probeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe listen: %v", err)
	}
	targetAddr := probeLn.Addr().String()
	_ = probeLn.Close()

	tmpDir := t.TempDir()
	argsFile := filepath.Join(tmpDir, "adb-args.txt")
	readyFile := filepath.Join(tmpDir, "adb-ready.txt")
	fakeADB := filepath.Join(tmpDir, "fake-adb")

	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$*\" > %q\nwhile [ ! -f %q ]; do sleep 0.01; done\nexit 0\n", argsFile, readyFile)
	if err := os.WriteFile(fakeADB, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake adb: %v", err)
	}
	t.Setenv("AEROTEST_ADB_PATH", fakeADB)

	// Background watcher starts a mock 5037 server on targetAddr as soon as fake-adb start-server is invoked.
	var (
		lnMu      sync.Mutex
		dynamicLn net.Listener
	)
	doneCh := make(chan struct{})
	defer func() {
		close(doneCh)
		lnMu.Lock()
		ln := dynamicLn
		lnMu.Unlock()
		if ln != nil {
			_ = ln.Close()
		}
	}()

	go func() {
		for {
			select {
			case <-doneCh:
				return
			default:
			}
			if _, err := os.Stat(argsFile); err == nil {
				ln, listenErr := net.Listen("tcp", targetAddr)
				if listenErr == nil {
					lnMu.Lock()
					dynamicLn = ln
					lnMu.Unlock()
					go func() {
						for {
							c, acceptErr := ln.Accept()
							if acceptErr != nil {
								return
							}
							go func(conn net.Conn) {
								defer conn.Close()
								cmd, err := readMockPacket(conn)
								if err == nil && cmd == "host:devices" {
									_, _ = conn.Write([]byte("OKAY"))
									_ = writeMockPayload(conn, "AutoStartedSerial\tdevice\n")
								}
							}(c)
						}
					}()
				}
				_ = os.WriteFile(readyFile, []byte("ok"), 0o644)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	depsMgr := deps.NewManagerWithConfig(deps.Config{HomeDir: tmpDir})
	client := NewClientWithConfig(Config{
		Addr: targetAddr,
		Deps: depsMgr,
	})

	devices, err := client.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices() after auto start-server failed: %v", err)
	}
	if devices["AutoStartedSerial"] != "device" {
		t.Fatalf("unexpected devices after auto start-server: %#v", devices)
	}
	recordedArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake adb args: %v", err)
	}
	if string(recordedArgs) != "start-server" {
		t.Fatalf("fake adb invoked with %q, want %q", string(recordedArgs), "start-server")
	}
}

func TestClient_AutoStartServerSlowerThanCommandTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script mock adb test runs on darwin/linux")
	}

	probeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe listen: %v", err)
	}
	targetAddr := probeLn.Addr().String()
	_ = probeLn.Close()

	tmpDir := t.TempDir()
	startedFile := filepath.Join(tmpDir, "adb-started.txt")
	readyFile := filepath.Join(tmpDir, "adb-ready.txt")
	fakeADB := filepath.Join(tmpDir, "fake-adb")

	// Sleep 150ms (> 80ms CommandTimeout, < 500ms StartServerTimeout) before signaling daemon startup.
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = \"warmup\" ]; then exit 0; fi\nsleep 0.15\nprintf '%%s' \"$*\" > %q\nwhile [ ! -f %q ]; do sleep 0.01; done\nexit 0\n", startedFile, readyFile)
	if err := os.WriteFile(fakeADB, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake adb: %v", err)
	}
	// Pre-warm vnode execution cache so macOS syspolicyd/amfid first-exec scan (~400ms) doesn't skew the 150ms vs 500ms timing test.
	if err := exec.Command(fakeADB, "warmup").Run(); err != nil {
		t.Fatalf("warmup fake adb: %v", err)
	}
	t.Setenv("AEROTEST_ADB_PATH", fakeADB)

	var (
		lnMu      sync.Mutex
		dynamicLn net.Listener
	)
	doneCh := make(chan struct{})
	defer func() {
		close(doneCh)
		lnMu.Lock()
		ln := dynamicLn
		lnMu.Unlock()
		if ln != nil {
			_ = ln.Close()
		}
	}()

	go func() {
		for {
			select {
			case <-doneCh:
				return
			default:
			}
			if _, err := os.Stat(startedFile); err == nil {
				ln, listenErr := net.Listen("tcp", targetAddr)
				if listenErr == nil {
					lnMu.Lock()
					dynamicLn = ln
					lnMu.Unlock()
					go func() {
						for {
							c, acceptErr := ln.Accept()
							if acceptErr != nil {
								return
							}
							go func(conn net.Conn) {
								defer conn.Close()
								cmd, err := readMockPacket(conn)
								if err == nil && cmd == "host:devices" {
									_, _ = conn.Write([]byte("OKAY"))
									_ = writeMockPayload(conn, "SlowBootSerial\tdevice\n")
								}
							}(c)
						}
					}()
				}
				_ = os.WriteFile(readyFile, []byte("ok"), 0o644)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	depsMgr := deps.NewManagerWithConfig(deps.Config{HomeDir: tmpDir})
	client := NewClientWithConfig(Config{
		Addr:               targetAddr,
		Deps:               depsMgr,
		CommandTimeout:     80 * time.Millisecond,
		StartServerTimeout: 500 * time.Millisecond,
	})

	devices, err := client.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices() failed when start-server (150ms) > CommandTimeout (80ms): %v", err)
	}
	if devices["SlowBootSerial"] != "device" {
		t.Fatalf("unexpected devices map: %#v", devices)
	}
}

func TestClient_RealHardware_Qin2ProSmoke(t *testing.T) {
	// Non-destructive read-only smoke test against local 127.0.0.1:5037 if Qin2Pro1911000823 is attached.
	probeConn, err := net.DialTimeout("tcp", DefaultServerAddr, 300*time.Millisecond)
	if err != nil {
		t.Skipf("local ADB server %s not running: %v", DefaultServerAddr, err)
	}
	_ = probeConn.Close()

	client := NewClientWithConfig(Config{Addr: DefaultServerAddr})
	devices, err := client.ListDevices(context.Background())
	if err != nil {
		t.Skipf("ListDevices on local ADB server failed: %v", err)
	}
	if devices["Qin2Pro1911000823"] != "device" {
		t.Skipf("Qin2Pro1911000823 not attached in 'device' state (found: %v)", devices)
	}

	snap, err := client.InspectDevice(context.Background(), "Qin2Pro1911000823")
	if err != nil {
		t.Fatalf("InspectDevice(Qin2Pro1911000823) error: %v", err)
	}
	t.Logf("Real hardware Qin 2 Pro snapshot: %+v", snap)

	if snap.Width != 576 || snap.Height != 1440 {
		t.Fatalf("Qin 2 Pro resolution = %dx%d, want 576x1440", snap.Width, snap.Height)
	}
	if snap.SDKInt != 28 {
		t.Fatalf("Qin 2 Pro SDKInt = %d, want 28", snap.SDKInt)
	}
	if snap.Battery < 1 || snap.Battery > 100 {
		t.Fatalf("Qin 2 Pro Battery = %d, want 1..100", snap.Battery)
	}
}

func TestParseWindowDumpFlagSecure(t *testing.T) {
	const normalLauncherWithBackgroundBankDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{11aa22b u0 NavigationBar0}:
    mAttrs={(0,0)(fillx84) ty=NAVIGATION_BAR fmt=TRANSLUCENT
      fl=NOT_FOCUSABLE NOT_TOUCH_MODAL SPLIT_TOUCH HARDWARE_ACCELERATED}
    mHasSurface=true isOnScreen=true isVisible=true
  Window #1 Window{33cc44d u0 com.google.android.apps.nexuslauncher/com.google.android.apps.nexuslauncher.NexusLauncherActivity}:
    mAttrs={(0,0)(fillxfill) sim={adjust=pan} ty=BASE_APPLICATION fmt=TRANSPARENT
      fl=LAYOUT_IN_SCREEN LAYOUT_INSET_DECOR SPLIT_TOUCH HARDWARE_ACCELERATED DRAWS_SYSTEM_BAR_BACKGROUNDS
      pfl=FORCE_DRAW_STATUS_BAR_BACKGROUND}
    mHasSurface=true isOnScreen=true isVisible=true
  Window #2 Window{99ee88f u0 com.bank.secure/com.bank.secure.LoginActivity}:
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION
      fl=LAYOUT_IN_SCREEN FLAG_SECURE HARDWARE_ACCELERATED}
    mHasSurface=false isOnScreen=false isVisible=false

  mCurrentFocus=Window{33cc44d u0 com.google.android.apps.nexuslauncher/com.google.android.apps.nexuslauncher.NexusLauncherActivity}
  mFocusedApp=ActivityRecord{771122a u0 com.google.android.apps.nexuslauncher/.NexusLauncherActivity t1}
`
	if ParseWindowDumpFlagSecure(normalLauncherWithBackgroundBankDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=false when Launcher is focused and banking window is in background")
	}

	const focusedBankingFlagSecureDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #1 Window{99ee88f u0 com.bank.secure/com.bank.secure.LoginActivity}:
    mOwnerUid=10288 showForAllUsers=false package=com.bank.secure
    mAttrs={(0,0)(fillxfill) sim={adjust=resize} ty=BASE_APPLICATION fmt=TRANSLUCENT
      fl=LAYOUT_IN_SCREEN LAYOUT_INSET_DECOR SPLIT_TOUCH HARDWARE_ACCELERATED FLAG_SECURE DRAWS_SYSTEM_BAR_BACKGROUNDS
      pfl=FORCE_DRAW_STATUS_BAR_BACKGROUND}
    mHasSurface=true isOnScreen=true isVisible=true
  mCurrentFocus=Window{99ee88f u0 com.bank.secure/com.bank.secure.LoginActivity}
`
	if !ParseWindowDumpFlagSecure(focusedBankingFlagSecureDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=true for focused banking login window with FLAG_SECURE")
	}

	const focusedAOSPSymbolicSecureDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #1 Window{ab12cd3 u0 com.fintech.wallet/com.fintech.wallet.PinActivity}:
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION
      fl=LAYOUT_IN_SCREEN LAYOUT_INSET_DECOR SPLIT_TOUCH HARDWARE_ACCELERATED SECURE DRAWS_SYSTEM_BAR_BACKGROUNDS
      pfl=FORCE_DRAW_STATUS_BAR_BACKGROUND FIT_INSETS_CONTROLLED}
    isOnScreen=true
    isVisible=true
  mCurrentFocus=Window{ab12cd3 u0 com.fintech.wallet/com.fintech.wallet.PinActivity}
`
	if !ParseWindowDumpFlagSecure(focusedAOSPSymbolicSecureDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=true for focused window with AOSP symbolic fl=... SECURE ...")
	}

	const visibleSecureInputMethodOverlayDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{fedcba1 u0 InputMethod}:
    mAttrs={(0,0)(fillxwrap) gr=BOTTOM CENTER_VERTICAL sim={adjust=pan} ty=INPUT_METHOD fmt=TRANSPARENT
      fl=NOT_FOCUSABLE LAYOUT_IN_SCREEN SPLIT_TOUCH HARDWARE_ACCELERATED SECURE}
    mHasSurface=true isOnScreen=true isVisible=true
  Window #1 Window{1234567 u0 com.shop.app/com.shop.app.CheckoutActivity}:
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION
      fl=LAYOUT_IN_SCREEN HARDWARE_ACCELERATED}
    mHasSurface=true isOnScreen=true isVisible=true
  mCurrentFocus=Window{1234567 u0 com.shop.app/com.shop.app.CheckoutActivity}
`
	if !ParseWindowDumpFlagSecure(visibleSecureInputMethodOverlayDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=true when visible InputMethod keyboard carries FLAG_SECURE")
	}

	const hexFlagSecureDump = `
  Window #1 Window{445566a u0 com.pay.pos/com.pay.pos.CardPinActivity}:
    mAttrs={fl=0x81812100 pfl=0x20000}
    isVisible=true
  mCurrentFocus=Window{445566a u0 com.pay.pos/com.pay.pos.CardPinActivity}
`
	if !ParseWindowDumpFlagSecure(hexFlagSecureDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=true when hex fl=0x81812100 has bit 0x2000 set")
	}

	const hexFlagNormalDump = `
  Window #1 Window{445566a u0 com.pay.pos/com.pay.pos.HomeActivity}:
    mAttrs={fl=0x81810100 pfl=0x20000}
    isVisible=true
  mCurrentFocus=Window{445566a u0 com.pay.pos/com.pay.pos.HomeActivity}
`
	if ParseWindowDumpFlagSecure(hexFlagNormalDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=false when hex fl=0x81810100 has bit 0x2000 clear")
	}

	// Fallback when mCurrentFocus is absent: must skip visible NavigationBar/StatusBar decor windows
	// and still detect FLAG_SECURE on the visible application window!
	const missingFocusWithSystemBarsAndSecureAppDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{11aa22b u0 NavigationBar0}:
    mAttrs={(0,0)(fillx84) ty=NAVIGATION_BAR fmt=TRANSLUCENT
      fl=NOT_FOCUSABLE NOT_TOUCH_MODAL SPLIT_TOUCH HARDWARE_ACCELERATED}
    mHasSurface=true isOnScreen=true isVisible=true
  Window #1 Window{22bb33c u0 StatusBar}:
    mAttrs={(0,0)(fillx72) ty=STATUS_BAR fmt=TRANSLUCENT
      fl=NOT_FOCUSABLE SPLIT_TOUCH HARDWARE_ACCELERATED}
    mHasSurface=true isOnScreen=true isVisible=true
  Window #2 Window{99ee88f u0 com.bank.secure/com.bank.secure.PinDialog}:
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION
      fl=LAYOUT_IN_SCREEN FLAG_SECURE HARDWARE_ACCELERATED}
    mHasSurface=true isOnScreen=true isVisible=true
`
	if !ParseWindowDumpFlagSecure(missingFocusWithSystemBarsAndSecureAppDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=true when mCurrentFocus is absent and Window #0/#1 are system bars above a FLAG_SECURE app window")
	}

	const missingFocusNormalAppDump = `
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{11aa22b u0 NavigationBar0}:
    mAttrs={(0,0)(fillx84) ty=NAVIGATION_BAR fl=NOT_FOCUSABLE}
    isVisible=true
  Window #1 Window{33cc44d u0 com.example.notes/.MainActivity}:
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION fl=LAYOUT_IN_SCREEN}
    isVisible=true
`
	if ParseWindowDumpFlagSecure(missingFocusNormalAppDump) {
		t.Fatal("expected ParseWindowDumpFlagSecure=false when mCurrentFocus is absent and no visible window has FLAG_SECURE")
	}
}

func TestClient_ReadBatteryInfoAndDetectFlagSecure(t *testing.T) {
	srv := newMockADBServer(t)
	srv.SetShellOutput("getprop ro.product.brand", "samsung\n")
	srv.SetShellOutput("getprop ro.product.model", "SM-S9180\n")
	srv.SetShellOutput("getprop ro.build.version.release", "14\n")
	srv.SetShellOutput("getprop ro.build.version.sdk", "34\n")
	srv.SetShellOutput("getprop ro.product.cpu.abi", "arm64-v8a\n")
	srv.SetShellOutput("wm size", "Physical size: 1080x2340\n")
	srv.SetShellOutput("dumpsys battery", "Current Battery Service state:\n  AC powered: true\n  level: 100\n  temperature: 432\n  sub-sensor:\n    level: 50\n    temperature: 210\n")
	srv.SetShellOutput("dumpsys window windows",
		"  Window #1 Window{99ee88f u0 com.bank.app/.LoginActivity}:\n    mAttrs={fl=LAYOUT_IN_SCREEN FLAG_SECURE}\n    isVisible=true\n  mCurrentFocus=Window{99ee88f u0 com.bank.app/.LoginActivity}\n")

	client := NewClientWithConfig(Config{Addr: srv.Addr()})
	ctx := context.Background()

	level, tempC, err := client.ReadBatteryInfo(ctx, "Qin2Pro1911000823")
	if err != nil {
		t.Fatalf("ReadBatteryInfo: %v", err)
	}
	if level != 100 || tempC != 43.2 {
		t.Fatalf("ReadBatteryInfo = (level=%d, tempC=%.1f), want (100, 43.2)", level, tempC)
	}

	secure, err := client.DetectFlagSecure(ctx, "Qin2Pro1911000823")
	if err != nil || !secure {
		t.Fatalf("DetectFlagSecure = (%v, %v), want (true, nil)", secure, err)
	}

	snap, err := client.InspectDevice(ctx, "Qin2Pro1911000823")
	if err != nil {
		t.Fatalf("InspectDevice: %v", err)
	}
	if snap.Battery != 100 || snap.BatteryTempC != 43.2 || !snap.FlagSecure {
		t.Fatalf("InspectDevice expected Battery=100 BatteryTempC=43.2 FlagSecure=true, got %+v", snap)
	}
}
