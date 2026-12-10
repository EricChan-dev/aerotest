package agentcore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/ios"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/webview"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

func (r *Runtime) newWDAClient(serial string, snapshotWDAURL string) *ios.WDAClient {
	ep, ok := r.wdaEndpoints.Get(serial)
	if !ok && strings.TrimSpace(snapshotWDAURL) != "" {
		ep = ios.WDAEndpoint{
			WDAURL:    strings.TrimSpace(snapshotWDAURL),
			MJPEGPort: ios.DefaultWDAMJPEGPort,
		}
	}
	return ios.NewWDAClient(serial, r.usbmux, ep)
}

func (r *Runtime) requireWebViewADB() (webview.ADBTransport, error) {
	wv, ok := r.adb.(webview.ADBTransport)
	if !ok || wv == nil {
		return nil, errors.New("agentcore: configured ADBProvider does not support WebView CDP transport")
	}
	return wv, nil
}

func (r *Runtime) trackIOSDevicesLoop(ctx context.Context) {
	defer r.wg.Done()
	if r.ios == nil {
		return
	}

	r.pollIOSDevicesOnce(ctx)

	ticker := time.NewTicker(r.iosPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pollIOSDevicesOnce(ctx)
		}
	}
}

func (r *Runtime) pollIOSDevicesOnce(ctx context.Context) {
	if ctx.Err() != nil || r.ios == nil {
		return
	}
	dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	discovered, err := r.ios.DiscoverDevices(dCtx)
	cancel()
	if err != nil || ctx.Err() != nil {
		return
	}

	incoming := make(map[string]protocol.DeviceSnapshot, len(discovered))
	for _, snap := range discovered {
		snap.Platform = protocol.PlatformIOS
		snap = r.enrichDeviceSnapshot(snap)
		incoming[snap.Serial] = snap
	}

	var (
		offlineSerials []string
		sessionsToStop []ActiveSession
		streamsToStop  []*activeRawStream
		toUpsert       []protocol.DeviceSnapshot
	)

	r.syncMu.Lock()
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		r.syncMu.Unlock()
		return
	}

	for serial, prev := range r.devices {
		if prev.EffectivePlatform() != protocol.PlatformIOS {
			continue
		}
		if _, stillPresent := incoming[serial]; !stillPresent {
			delete(r.devices, serial)
			offlineSerials = append(offlineSerials, serial)
			for id, sess := range r.sessions {
				if sess.Serial() == serial {
					sessionsToStop = append(sessionsToStop, sess)
					delete(r.sessions, id)
				}
			}
			for id, st := range r.streams {
				if st.serial == serial {
					streamsToStop = append(streamsToStop, st)
					delete(r.streams, id)
				}
			}
		}
	}

	for serial, snap := range incoming {
		prev, existed := r.devices[serial]
		changed := !existed ||
			prev.Model != snap.Model ||
			prev.AndroidVersion != snap.AndroidVersion ||
			prev.ConnectionType != snap.ConnectionType ||
			prev.Width != snap.Width ||
			prev.Height != snap.Height ||
			prev.Battery != snap.Battery ||
			prev.WDAURL != snap.WDAURL
		r.devices[serial] = snap
		if changed {
			toUpsert = append(toUpsert, snap)
		}
	}
	r.mu.Unlock()

	for _, serial := range offlineSerials {
		_ = r.emitControl(ctx, protocol.CtrlDeviceOffline, protocol.DeviceOfflinePayload{
			AgentID: r.info.ID,
			Serial:  serial,
		})
	}
	for _, snap := range toUpsert {
		_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, snap)
	}
	r.syncMu.Unlock()

	for _, sess := range sessionsToStop {
		_ = sess.Stop()
		_ = r.emitControl(ctx, protocol.CtrlSessionStopped, protocol.SessionStoppedPayload{
			SessionID: sess.ID(),
			Serial:    sess.Serial(),
			ErrMsg:    "iOS device disconnected",
		})
	}
	for _, st := range streamsToStop {
		st.stop()
	}
}

func (r *Runtime) handlePhase2Control(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, bool, error) {
	switch env.Type {
	case protocol.CtrlWebViewList:
		pl, err := protocol.DecodeControlPayload[protocol.WebViewListPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		serial := strings.TrimSpace(pl.Serial)
		if serial == "" {
			ack, fErr := failAck(errors.New("device.webview.list requires non-empty serial"))
			return ack, true, fErr
		}
		devSnap, err := r.resolveOnlineDevice(ctx, serial)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		var targets []protocol.WebViewTarget
		if devSnap.EffectivePlatform() == protocol.PlatformIOS {
			targets, err = webview.ListIOSWebViews(ctx, devSnap.Serial, r.iosWebKitProxyURL)
		} else {
			wvADB, aErr := r.requireWebViewADB()
			if aErr != nil {
				ack, fErr := failAck(aErr)
				return ack, true, fErr
			}
			targets, err = webview.ListAndroidWebViews(ctx, wvADB, devSnap.Serial)
		}
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if targets == nil {
			targets = []protocol.WebViewTarget{}
		}
		ack, err := protocol.NewControlAckData(targets)
		if err != nil {
			fAck, fErr := failAck(err)
			return fAck, true, fErr
		}
		return ack, true, nil

	case protocol.CtrlWebViewEval:
		pl, err := protocol.DecodeControlPayload[protocol.WebViewEvalPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		serial := strings.TrimSpace(pl.Serial)
		targetID := strings.TrimSpace(pl.TargetID)
		socketName := strings.TrimSpace(pl.SocketName)
		if serial == "" || targetID == "" || strings.TrimSpace(pl.Expression) == "" {
			ack, fErr := failAck(errors.New("device.webview.eval requires serial, targetId, and expression"))
			return ack, true, fErr
		}
		if err := webview.ValidateTargetID(targetID); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		devSnap, err := r.resolveOnlineDevice(ctx, serial)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		var evalRes protocol.WebViewEvalResult
		if devSnap.EffectivePlatform() == protocol.PlatformIOS {
			if socketName == "" {
				socketName = webview.IOSWebKitSocketName
			}
			if vErr := webview.ValidateSocketNameForPlatform(protocol.PlatformIOS, socketName); vErr != nil {
				ack, fErr := failAck(vErr)
				return ack, true, fErr
			}
			evalRes, err = webview.EvaluateIOSJavaScript(ctx, devSnap.Serial, r.iosWebKitProxyURL, targetID, pl.Expression)
		} else {
			if vErr := webview.ValidateSocketNameForPlatform(protocol.PlatformAndroid, socketName); vErr != nil {
				ack, fErr := failAck(vErr)
				return ack, true, fErr
			}
			wvADB, aErr := r.requireWebViewADB()
			if aErr != nil {
				ack, fErr := failAck(aErr)
				return ack, true, fErr
			}
			evalRes, err = webview.EvaluateJavaScript(ctx, wvADB, devSnap.Serial, socketName, targetID, pl.Expression)
		}
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		ack, err := protocol.NewControlAckData(evalRes)
		if err != nil {
			fAck, fErr := failAck(err)
			return fAck, true, fErr
		}
		return ack, true, nil

	case protocol.CtrlWebViewCDPStart:
		pl, err := protocol.DecodeControlPayload[protocol.WebViewCDPStartPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleWebViewCDPStart(ctx, pl); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlIOSConfigureWDA:
		pl, err := protocol.DecodeControlPayload[protocol.IOSConfigureWDAPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		st, err := r.handleIOSConfigureWDA(ctx, pl)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		ack, err := protocol.NewControlAckData(st)
		if err != nil {
			fAck, fErr := failAck(err)
			return fAck, true, fErr
		}
		return ack, true, nil

	case protocol.CtrlIOSDDIStatus:
		pl, err := protocol.DecodeControlPayload[protocol.IOSDDIStatusPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		st, err := r.handleIOSDDIStatus(ctx, pl)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		ack, err := protocol.NewControlAckData(st)
		if err != nil {
			fAck, fErr := failAck(err)
			return fAck, true, fErr
		}
		return ack, true, nil

	default:
		return protocol.ControlAckPayload{}, false, nil
	}
}

func (r *Runtime) handleWebViewCDPStart(reqCtx context.Context, pl protocol.WebViewCDPStartPayload) error {
	streamID := strings.TrimSpace(pl.StreamID)
	serial := strings.TrimSpace(pl.Serial)
	socketName := strings.TrimSpace(pl.SocketName)
	targetID := strings.TrimSpace(pl.TargetID)
	if streamID == "" || serial == "" || socketName == "" || targetID == "" {
		return errors.New("device.webview.cdp.start requires streamId, serial, socketName, and targetId")
	}
	if err := webview.ValidateTargetID(targetID); err != nil {
		return err
	}

	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		return errors.New("agentcore: runtime is stopping")
	}
	baseCtx := r.runCtx
	r.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	devSnap, err := r.resolveOnlineDevice(reqCtx, serial)
	if err != nil {
		return err
	}
	if err := webview.ValidateSocketNameForPlatform(devSnap.EffectivePlatform(), socketName); err != nil {
		return err
	}

	r.stopRawStream(streamID)

	streamCtx, streamCancel := context.WithCancel(baseCtx)
	stopReqWatch := context.AfterFunc(reqCtx, streamCancel)

	pipe, err := r.bridge.OpenSessionStream(streamCtx, streamID)
	if err != nil {
		stopReqWatch()
		streamCancel()
		return fmt.Errorf("open CDP raw stream %q: %w", streamID, err)
	}

	var cdpConn *websocket.Conn
	if devSnap.EffectivePlatform() == protocol.PlatformIOS {
		cdpConn, err = webview.DialIOSCDPTarget(streamCtx, devSnap.Serial, r.iosWebKitProxyURL, targetID)
	} else {
		var wvADB webview.ADBTransport
		wvADB, err = r.requireWebViewADB()
		if err == nil {
			cdpConn, err = webview.DialAndroidCDPTarget(streamCtx, wvADB, devSnap.Serial, socketName, targetID)
		}
	}
	if err != nil {
		stopReqWatch()
		streamCancel()
		_ = pipe.Close()
		return err
	}

	if !stopReqWatch() {
		_ = cdpConn.CloseNow()
		_ = pipe.Close()
		streamCancel()
		if err := reqCtx.Err(); err != nil {
			return err
		}
	}

	entry := &activeRawStream{
		streamID: streamID,
		serial:   devSnap.Serial,
		cancel:   streamCancel,
		pipe:     pipe,
		extraStop: func() {
			_ = cdpConn.CloseNow()
		},
	}

	var prev *activeRawStream
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		entry.stop()
		return errors.New("agentcore: runtime is stopping")
	}
	if existing, exists := r.streams[streamID]; exists {
		prev = existing
	}
	r.streams[streamID] = entry
	r.mu.Unlock()
	if prev != nil {
		prev.stop()
	}

	go func() {
		defer func() {
			entry.stop()
			r.mu.Lock()
			if cur, ok := r.streams[streamID]; ok && cur == entry {
				delete(r.streams, streamID)
			}
			r.mu.Unlock()
		}()
		_ = webview.BridgeCDPStream(streamCtx, cdpConn, pipe)
	}()

	return nil
}

func (r *Runtime) handleIOSConfigureWDA(ctx context.Context, pl protocol.IOSConfigureWDAPayload) (protocol.IOSWDAStatus, error) {
	serial := strings.TrimSpace(pl.Serial)
	if serial == "" {
		return protocol.IOSWDAStatus{}, errors.New("device.ios.wda requires non-empty serial")
	}
	wdaURL := strings.TrimSpace(pl.WDAURL)
	if !pl.ProbeOnly && wdaURL != "" {
		if err := ios.ValidateWDAURL(wdaURL); err != nil {
			return protocol.IOSWDAStatus{}, err
		}
	}

	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return protocol.IOSWDAStatus{}, err
	}

	var ep ios.WDAEndpoint
	if pl.ProbeOnly {
		if existing, ok := r.wdaEndpoints.Get(devSnap.Serial); ok {
			ep = existing
		} else if strings.TrimSpace(devSnap.WDAURL) != "" {
			ep = ios.WDAEndpoint{WDAURL: strings.TrimSpace(devSnap.WDAURL), MJPEGPort: ios.DefaultWDAMJPEGPort}
		}
	} else {
		if wdaURL == "" && pl.MJPEGPort <= 0 {
			r.wdaEndpoints.Delete(devSnap.Serial)
			ep = ios.WDAEndpoint{}
		} else {
			ep = r.wdaEndpoints.Set(devSnap.Serial, ios.WDAEndpoint{
				WDAURL:    wdaURL,
				MJPEGPort: pl.MJPEGPort,
			})
		}

		r.syncMu.Lock()
		var updated *protocol.DeviceSnapshot
		r.mu.Lock()
		if cur, ok := r.devices[devSnap.Serial]; ok && cur.WDAURL != ep.WDAURL {
			cur.WDAURL = ep.WDAURL
			r.devices[devSnap.Serial] = cur
			cp := cur
			updated = &cp
		}
		r.mu.Unlock()
		if updated != nil {
			_ = r.emitControl(ctx, protocol.CtrlDeviceUpsert, *updated)
		}
		r.syncMu.Unlock()
	}

	client := ios.NewWDAClient(devSnap.Serial, r.usbmux, ep)
	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	st, _ := client.ProbeStatus(pCtx)
	return st, nil
}

func (r *Runtime) handleIOSDDIStatus(ctx context.Context, pl protocol.IOSDDIStatusPayload) (protocol.IOSDDIStatus, error) {
	serial := strings.TrimSpace(pl.Serial)
	if serial == "" {
		return protocol.IOSDDIStatus{}, errors.New("device.ios.ddi.status requires non-empty serial")
	}
	downloadURL := strings.TrimSpace(pl.DownloadURL)
	if downloadURL != "" {
		if err := ios.ValidateDDIDownloadURL(downloadURL); err != nil {
			return protocol.IOSDDIStatus{}, err
		}
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return protocol.IOSDDIStatus{}, err
	}
	ver := strings.TrimSpace(devSnap.AndroidVersion)
	if downloadURL != "" {
		if _, dErr := r.ddi.EnsureDDI(ctx, ver, downloadURL, pl.SHA256); dErr != nil {
			return protocol.IOSDDIStatus{}, dErr
		}
	}
	return r.ddi.CheckStatus(ctx, devSnap.Serial, ver), nil
}
