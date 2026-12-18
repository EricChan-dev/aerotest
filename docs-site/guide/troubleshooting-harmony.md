# HarmonyOS NEXT Troubleshooting

AeroTest v1.3.0 natively supports **HarmonyOS NEXT**, covering 60fps remote control, `.hap`/`.hsp` installation, UI hierarchy inspection (`uitest`), ArkWeb WebView CDP debugging, transparent remote HDC tunnels, and live `hilog` streaming.

---

## 1. `hdc` Driver Detection & `PATH` Setup

AeroTest communicates with HarmonyOS NEXT devices through the local `hdc` (HarmonyOS Device Connector) toolchain. If your device does not appear in Device Hub:

### Step 1: Verify `hdc` via `aerotest doctor` or Terminal
```bash
which hdc
hdc -v
hdc list targets
```

- **If `hdc: command not found`**:
  - Install DevEco Studio or the standalone HarmonyOS Command Line Tools, and add the `toolchains` directory to your `PATH`:
    - macOS typical path: `/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains`
    - Windows typical path: `C:\Program Files\Huawei\DevEco Studio\sdk\default\openharmony\toolchains`
  - Restart your terminal and re-run `aerotest doctor`.

### Step 2: Authorize USB Debugging on the Phone
1. Go to **Settings → About phone** and tap **Software version** 7 times to enable Developer Options.
2. Open **Settings → System → Developer options** and turn on **USB debugging**.
3. Reconnect the USB cable and tap **Allow** on the authorization prompt.
4. If `hdc list targets` returns `[Empty]`, verify the cable carries data and restart the `hdc` daemon:
   ```bash
   hdc kill -r
   hdc list targets
   ```

---

## 2. 64-Character UDID & Signing Profile Pre-Check

Installing any debug `.hap` or `.hsp` on HarmonyOS NEXT enforces strict signature and **64-character UDID** verification against the provisioning profile (`.p7b`).

### Retrieve the Device's 64-Character UDID
```bash
hdc shell bm get --udid
```

### Common Signing & Pre-Check Errors

| Symptom / Error Code | Root Cause | Resolution |
| :--- | :--- | :--- |
| `code:9568289` / `signature verification failed` | Package is unsigned or signed with an invalid certificate | Sign the `.hap`/`.hsp` with a valid debug certificate in DevEco Studio or the signing CLI before uploading. |
| `code:9568322` / `grant request permissions failed` | App requests restricted ACL permissions missing from the profile | Request the ACL permissions in AppGallery Connect, regenerate the `.p7b` profile, and re-sign. |
| `UDID not in profile` / `verify provision failed` | The device's 64-char UDID is not registered in the `.p7b` profile | Copy the UDID from `hdc shell bm get --udid`, add it to your debug device list, regenerate the profile, and re-sign. |

::: tip Pre-Check UDIDs Before Batch Installs
Before pushing a `.hap` to multiple HarmonyOS devices at once, confirm every target device's 64-char UDID is included in the same `.p7b` debug profile to avoid partial batch failures.
:::

---

## 3. `.hap` / `.hsp` Installation Failures

### Multi-Module Apps (`.hap` + `.hsp` Shared Packages)
When an app splits functionality across an entry `.hap` and dynamic shared `.hsp` libraries:
- Installing only the `.hap` without its required `.hsp` fails with a missing dependency error;
- Install the `.hap` together with its matching `.hsp` packages, or deploy the bundled `.app` artifact.

### Version Downgrade & Signature Conflicts
- If an existing install has a higher version code or different signature, uninstall it first via Device Hub or `hdc uninstall <bundleName>`, then reinstall.
- Ensure sufficient free storage on the device if installation times out.

---

## 4. Frame Queue Buildup & Connection Recovery

During transient USB hiccups, resolution switches, or heavy CPU load, video frames can momentarily pause:
1. **Latest-Frame-First Queue**: AeroTest's HarmonyOS video pipeline drops stale queued frames automatically so remote control never falls behind by seconds.
2. **Disconnect Debounce & Single-Device Recovery**: Brief `hdc` drops are absorbed by the debounce layer; if the channel actually dies, AeroTest rebuilds only that device's video stream and `uitest` session without interrupting other connected devices.
3. **Manual Reset**: After an OS update or long sleep, click **Refresh Session** on the canvas toolbar and confirm `hdc list targets` still sees the device.

---

## 5. ArkWeb WebView CDP & Remote `hdc` Tunnel

- **ArkWeb WebView Inspector shows empty list**:
  1. Ensure your debug build enables WebView debugging (`webview.WebviewController.setWebDebuggingAccess(true)`).
  2. Keep the ArkWeb page active in the foreground, then refresh the inspector.
- **Using Transparent Remote HDC Tunnels**:
  ```bash
  aerotest connect <DEVICE_SERIAL> --target harmony_hdc
  ```
  If your local `hdc` cannot talk to the tunneled port, verify that your local `hdc` major version matches the `hdc` version running on the AeroTest host.
